/**
 * Ringkasan konsistensi keuangan per periode (#92).
 */

import { getPeriodBounds, filterOrdersByPeriod } from './orderPeriods.js';

/**
 * Pure financial consistency summary:
 * Recorded Revenue (PAID + UNPAID) === cash + qris + receivable strictly to the rupiah.
 * WAITING_APPROVAL is intentionally isolated out of Revenue & Payment Mix until confirmed.
 */
export function computeFinancialSummary(
  orders,
  shifts = [],
  period = 'today',
  refDate = new Date(),
  customRange = null,
  writeOffs = []
) {
  const periodOrders = filterOrdersByPeriod(orders, period, refDate, customRange);
  const { startMs, endMs } = getPeriodBounds(period, refDate, customRange);

  let recordedRevenue = 0;
  let recordedHpp = 0;
  let cash = 0;
  let qris = 0;
  let receivable = 0;
  let waitingCount = 0;
  let waitingTotal = 0;
  let recordedOrderCount = 0;

  for (const o of periodOrders) {
    if (o.status === 'WAITING_APPROVAL') {
      waitingCount += 1;
      waitingTotal += Number(o.grand_total || 0);
      continue;
    }
    if (o.status !== 'PAID' && o.status !== 'UNPAID') continue;

    recordedOrderCount += 1;
    const grand = Math.round(Number(o.grand_total || 0));
    const hpp = Math.round(Number(o.total_hpp || 0));
    recordedRevenue += grand;
    recordedHpp += hpp;

    if (o.status === 'PAID') {
      if (o.payment_method === 'QRIS') qris += grand;
      else cash += grand;
    } else {
      const paid = Math.round(Number(o.paid_total || 0));
      if (paid > 0) {
        if (o.payment_method === 'QRIS') qris += paid;
        else cash += paid;
      }
      receivable += Math.max(0, grand - paid);
    }
  }

  let cashOutTotal = 0;
  const seenMv = new Set();
  for (const sh of shifts) {
    if (!sh || !Array.isArray(sh.movements)) continue;
    for (const m of sh.movements) {
      if (seenMv.has(m.id)) continue;
      seenMv.add(m.id);
      const t = new Date(m.created_at).getTime();
      if (Number.isFinite(t) && t >= startMs && t <= endMs) {
        cashOutTotal += Math.round(Number(m.amount || 0));
      }
    }
  }

  let writeOffLossTotal = 0;
  for (const w of writeOffs || []) {
    if (!w || w.type !== 'EXPIRED_DAMAGED') continue;
    const t = new Date(w.created_at).getTime();
    if (Number.isFinite(t) && t >= startMs && t <= endMs) {
      writeOffLossTotal += Math.round(Number(w.loss_amount || 0));
    }
  }

  const grossProfit = recordedRevenue - recordedHpp;
  const netProfit = grossProfit - cashOutTotal - writeOffLossTotal;
  const mixTotal = cash + qris + receivable;
  const denom = Math.max(1, mixTotal);
  const cashPct = mixTotal > 0 ? Math.round((cash / denom) * 100) : 0;
  const qrisPct = mixTotal > 0 ? Math.round((qris / denom) * 100) : 0;

  return {
    recordedOrderCount,
    recordedRevenue,
    recordedHpp,
    grossProfit,
    cashOutTotal,
    writeOffLossTotal,
    netProfit,
    waitingCount,
    waitingTotal,
    cash,
    qris,
    receivable,
    mixTotal,
    cashPct,
    qrisPct,
    receivablePct: mixTotal > 0 ? Math.max(0, 100 - cashPct - qrisPct) : 0,
  };
}

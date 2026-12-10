/**
 * Util periode laporan: batas waktu & filter order per periode (#92).
 */

export function getPeriodBounds(period = 'today', refDate = new Date(), customRange = null) {
  const ref = refDate instanceof Date ? refDate : new Date(refDate);
  if (period === 'custom' && customRange && (customRange.startDate || customRange.endDate)) {
    const startStr = customRange.startDate || customRange.endDate;
    const endStr = customRange.endDate || customRange.startDate;
    const s = new Date(`${startStr}T00:00:00`);
    const e = new Date(`${endStr}T23:59:59.999`);
    if (!Number.isNaN(s.getTime()) && !Number.isNaN(e.getTime())) {
      const startMs = Math.min(s.getTime(), e.getTime());
      const endMs = Math.max(s.getTime(), e.getTime());
      return { startMs, endMs };
    }
  }

  const daysBack = period === '30d' ? 29 : period === '7d' ? 6 : 0;
  const start = new Date(ref);
  start.setDate(start.getDate() - daysBack);
  start.setHours(0, 0, 0, 0);
  const end = new Date(ref);
  end.setHours(23, 59, 59, 999);
  return { startMs: start.getTime(), endMs: end.getTime() };
}

export function filterOrdersByPeriod(orders, period = 'today', refDate = new Date(), customRange = null) {
  const { startMs, endMs } = getPeriodBounds(period, refDate, customRange);
  return orders.filter((o) => {
    const t = new Date(o.ordered_at).getTime();
    return Number.isFinite(t) && t >= startMs && t <= endMs;
  });
}

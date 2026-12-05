import {
  DUMMY_STORE,
  DUMMY_PRODUCTS,
  DUMMY_CUSTOMERS,
  DUMMY_INITIAL_ORDERS,
  DUMMY_INITIAL_SHIFT,
  DUMMY_SHIFT_HISTORY,
  DUMMY_PRIOR_6D_TREND,
} from './mockData.js';
import { matchCatalog } from './quickTypeParser.js';
import {
  validateQrisPayload,
  generateDynamicQris,
  extractQrisMeta,
  renderQrToCanvas,
} from './qrisEmvco.js';

const STORAGE_KEY = 'serambi_proto_state_v3';
const SCHEME_KEY = 'serambi_color_scheme';

function clone(obj) {
  return JSON.parse(JSON.stringify(obj));
}

function roundQty(n) {
  return Math.round(Number(n) * 1000) / 1000;
}

function parseRupiahInput(val) {
  const digits = String(val ?? '').replace(/[^0-9]/g, '');
  return digits ? Math.max(0, parseInt(digits, 10)) : 0;
}

/**
 * Pure server-mirrored pricing rule (anti-bocor: STAFF cannot override price or toggle wholesale).
 * Wholesale discount is completely optional per unit:
 * - If wholesale_price is empty/null -> always use retail_price (supports single-price or multi-unit DUS/SLOP only).
 * - If wholesale_min_qty > 0 and qty >= wholesale_min_qty -> automatic wholesale price.
 * - Else if customer is Owner-marked WHOLESALE and wholesale_price > 0 -> automatic wholesale price.
 */
export function resolveUnitPrice(unitObj, qty = 1, customer = null) {
  if (!unitObj) return { price: 0, isWholesale: false, reason: '' };
  const basePrice = Math.max(0, Number(unitObj.retail_price ?? unitObj.price ?? 0));
  const wsPrice = Number(unitObj.wholesale_price || 0);
  const wsMin = Number(unitObj.wholesale_min_qty || 0);
  const q = Number(qty || 0);

  if (wsPrice > 0 && wsPrice < basePrice) {
    if (wsMin > 0 && q >= wsMin) {
      return {
        price: wsPrice,
        isWholesale: true,
        reason: `Grosir ≥ ${wsMin} ${unitObj.unit}`,
      };
    }
    if (customer?.default_tier === 'WHOLESALE') {
      return {
        price: wsPrice,
        isWholesale: true,
        reason: 'Harga Langganan',
      };
    }
  }

  return { price: basePrice, isWholesale: false, reason: '' };
}

export function formatRp(n) {
  const num = Math.round(Number(n) || 0);
  const sign = num < 0 ? '−' : '';
  return `${sign}Rp ${Math.abs(num).toLocaleString('id-ID')}`;
}

export function formatCompactRp(n) {
  const num = Math.round(Number(n) || 0);
  const abs = Math.abs(num);
  if (abs >= 1_000_000) return `${(num / 1_000_000).toFixed(1).replace(/\.0$/, '')}jt`;
  if (abs >= 1_000) return `${Math.round(num / 1_000)}rb`;
  return String(num);
}

export function formatTimeHms(iso) {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '-';
  return d.toLocaleTimeString('id-ID', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  });
}

export function formatTimeHm(iso) {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '-';
  return d.toLocaleTimeString('id-ID', {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  });
}

export function formatShortDate(iso) {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '-';
  return d.toLocaleDateString('id-ID', { weekday: 'short', day: 'numeric', month: 'short' });
}

export function formatMinutesAgo(iso) {
  if (!iso) return '-';
  const diffMs = Date.now() - new Date(iso).getTime();
  const mins = Math.max(0, Math.floor(diffMs / 60000));
  if (mins < 60) return `${mins} mnt lalu`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs} jam lalu`;
  return `${Math.floor(hrs / 24)} hari lalu`;
}

export function daysUntil(dateStr) {
  if (!dateStr) return null;
  const target = new Date(`${dateStr}T00:00:00`);
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  return Math.round((target.getTime() - today.getTime()) / 86400000);
}

async function compressImageToWebp(file, maxDim = 960, quality = 0.75) {
  let bitmap;
  try {
    bitmap = await createImageBitmap(file);
  } catch {
    bitmap = await new Promise((resolve, reject) => {
      const img = new Image();
      const url = URL.createObjectURL(file);
      img.onload = () => {
        URL.revokeObjectURL(url);
        resolve(img);
      };
      img.onerror = () => {
        URL.revokeObjectURL(url);
        reject(new Error('Gagal membaca gambar.'));
      };
      img.src = url;
    });
  }

  const w = bitmap.width;
  const h = bitmap.height;
  const scale = Math.min(1, maxDim / Math.max(w, h));
  const outW = Math.max(1, Math.round(w * scale));
  const outH = Math.max(1, Math.round(h * scale));

  const canvas = document.createElement('canvas');
  canvas.width = outW;
  canvas.height = outH;
  const ctx = canvas.getContext('2d');
  ctx.drawImage(bitmap, 0, 0, outW, outH);
  if (typeof bitmap.close === 'function') bitmap.close();

  const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/webp', quality));
  if (!blob) throw new Error('Browser tidak mendukung kompresi WebP.');

  const dataUrl = await new Promise((resolve) => {
    const reader = new FileReader();
    reader.onloadend = () => resolve(reader.result);
    reader.readAsDataURL(blob);
  });

  return {
    dataUrl,
    sizeKb: Math.max(1, Math.round(blob.size / 1024)),
    label: `nota-${Date.now().toString().slice(-4)}.webp`,
  };
}

function attachDialogFallbacks() {
  for (const dlg of document.querySelectorAll('dialog[closedby="any"]')) {
    if (dlg.dataset.fallbackBound) continue;
    dlg.dataset.fallbackBound = '1';

    dlg.addEventListener('close', () => {
      dlg.returnValue = '';
    });

    if (!('closedBy' in HTMLDialogElement.prototype)) {
      const isOutside = (e) => {
        const r = dlg.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      let downOut = false;
      dlg.addEventListener('pointerdown', (e) => {
        downOut = isOutside(e);
      });
      dlg.addEventListener('pointerup', (e) => {
        if (downOut && isOutside(e)) dlg.close();
      });
    }
  }
}

export function createPosApp() {
  return {
    store: DUMMY_STORE,
    role: 'STAFF', // 'STAFF' | 'OWNER'
    activeTab: 'beranda', // 'beranda' | 'transaksi' | 'laci' | 'barang' | 'laporan'
    orderFilter: 'PENDING', // 'PENDING' | 'OPEN_BILL' | 'PAID' | 'VOIDED'
    rackFilter: 'ALL',
    colorSchemePref: 'light dark',
    resolvedDark: false,
    txStep: 1, // 1 = Pilih Barang, 2 = Pilih Pembayaran

    products: [],
    customers: [],
    orders: [],
    shift: null,
    shiftHistory: [],
    lastClosedSummary: null,
    customStaticQris: '',

    // Kasir state
    selectedCustomerId: 1,
    queueLabel: '',
    cart: [],
    editingOrderId: null,
    searchQuery: '',
    stockSearchQuery: '',
    searchShake: false,

    // Transient UI & modal states
    isSubmitting: false,
    toasts: [],
    liveMessage: '',

    // Payment & Receipt sheets
    payMethod: 'CASH', // 'CASH' | 'QRIS' | 'UNPAID' | 'PENDING'
    cashReceivedInput: '',
    dpAmountInput: '',
    dpMethod: 'CASH',
    checkoutError: '',
    dynamicQrisPayload: '',
    qrisMeta: { merchantName: DUMMY_STORE.name, nmid: '' },
    activeReceiptOrder: null,

    // Detail modals (Tap any transaction or past shift!)
    activeOrderDetail: null,
    activeShiftDetail: null,

    // Void modal
    voidTargetOrder: null,
    voidReason: '',
    voidShake: false,

    // Installment modal
    installmentTargetOrder: null,
    installmentAmount: '',
    installmentMethod: 'CASH',
    installmentError: '',

    // Owner: Add New Product modal (no mandatory photo, supports marker alias & optional wholesale/2nd unit)
    addProductForm: {
      name: '',
      alias: '',
      rack: 'RAK A1',
      unit_name: 'PAK',
      retail_price: '',
      cost_price: '',
      stock: '10',
      min_stock: '5',
      wholesale_min_qty: '',
      wholesale_price: '',
      unit2_name: '',
      unit2_conversion: '',
      unit2_price: '',
      error: '',
    },

    // Owner: Price & Wholesale Rule Editor
    priceRuleProductId: null,
    priceRuleProductName: '',
    priceRuleAlias: '',
    priceRuleUnits: [],
    priceRuleError: '',

    // Owner: Stock-in modal
    stockInForm: { product_id: '', qty: '', unit_cost: '', expiry_date: '', error: '' },

    // Shift modals (clean 3-step Laci Kas flow!)
    openShiftForm: { pic_name: 'Karyawan 1', opening_cash: '200000' },
    closeShiftForm: { actual_cash: '', error: '' },
    movementForm: {
      amount: '',
      notes: '',
      proof_data_url: null,
      proof_label: '',
      proof_size_kb: 0,
      compressing: false,
      error: '',
    },

    // Reports & Settings
    selectedChartDayIndex: 6, // 0..6 (6 = Hari Ini)
    activeReportKey: 'receivables',
    qrisSettingsInput: '',
    qrisSettingsError: '',
    quickCustomerForm: { name: '', phone_wa: '', default_tier: 'RETAIL' },

    init() {
      this.loadState();
      this.syncColorScheme();
      this.$nextTick(() => attachDialogFallbacks());

      window.addEventListener('storage', (e) => {
        if (e.key === SCHEME_KEY) this.syncColorScheme();
      });

      window.addEventListener('keydown', (e) => {
        if (e.key === '/' && !['INPUT', 'TEXTAREA', 'SELECT'].includes(document.activeElement?.tagName)) {
          e.preventDefault();
          this.openNewTransaction();
        }
      });

      this.$watch('role', () => this.saveState());
      this.$watch('cart', () => this.saveState());
      this.$watch('orders', () => this.saveState());
      this.$watch('products', () => this.saveState());
      this.$watch('shift', () => this.saveState());
      this.$watch('shiftHistory', () => this.saveState());
    },

    loadState() {
      try {
        const raw = localStorage.getItem(STORAGE_KEY);
        if (raw) {
          const s = JSON.parse(raw);
          this.role = s.role === 'OWNER' ? 'OWNER' : 'STAFF';
          this.activeTab = s.activeTab || 'beranda';
          this.selectedCustomerId = s.selectedCustomerId || 1;
          this.queueLabel = s.queueLabel || '';
          this.cart = Array.isArray(s.cart) ? s.cart : [];
          this.products = Array.isArray(s.products) ? s.products : clone(DUMMY_PRODUCTS);
          this.customers = Array.isArray(s.customers) ? s.customers : clone(DUMMY_CUSTOMERS);
          this.orders = Array.isArray(s.orders) ? s.orders : clone(DUMMY_INITIAL_ORDERS);
          this.shift = s.shift || clone(DUMMY_INITIAL_SHIFT);
          this.shiftHistory = Array.isArray(s.shiftHistory)
            ? s.shiftHistory
            : clone(DUMMY_SHIFT_HISTORY);
          this.lastClosedSummary = s.lastClosedSummary || null;
          this.customStaticQris = s.customStaticQris || '';
          this.editingOrderId = s.editingOrderId || null;
          this.validateRoleTab();
          return;
        }
      } catch {
        // Fallback to clean seed state
      }
      this.resetDemoState(false);
    },

    saveState() {
      try {
        localStorage.setItem(
          STORAGE_KEY,
          JSON.stringify({
            role: this.role,
            activeTab: this.activeTab,
            selectedCustomerId: this.selectedCustomerId,
            queueLabel: this.queueLabel,
            cart: this.cart,
            products: this.products,
            customers: this.customers,
            orders: this.orders,
            shift: this.shift,
            shiftHistory: this.shiftHistory,
            lastClosedSummary: this.lastClosedSummary,
            customStaticQris: this.customStaticQris,
            editingOrderId: this.editingOrderId,
          })
        );
      } catch {
        // Ignore quota errors
      }
    },

    resetDemoState(notify = true) {
      this.role = 'STAFF';
      this.activeTab = 'beranda';
      this.orderFilter = 'PENDING';
      this.rackFilter = 'ALL';
      this.selectedCustomerId = 1;
      this.queueLabel = '';
      this.cart = [];
      this.editingOrderId = null;
      this.txStep = 1;
      this.searchQuery = '';
      this.stockSearchQuery = '';
      this.selectedChartDayIndex = 6;
      this.products = clone(DUMMY_PRODUCTS);
      this.customers = clone(DUMMY_CUSTOMERS);
      this.orders = clone(DUMMY_INITIAL_ORDERS);
      this.shift = clone(DUMMY_INITIAL_SHIFT);
      this.shiftHistory = clone(DUMMY_SHIFT_HISTORY);
      this.lastClosedSummary = null;
      this.customStaticQris = '';
      this.saveState();
      if (notify) this.pushToast('Data simulasi di-reset ke kondisi awal.');
    },

    // --- Color scheme (Modern Web Guidance dark-mode-toggle) ---
    syncColorScheme() {
      let stored = null;
      try {
        stored = localStorage.getItem(SCHEME_KEY);
      } catch {
        stored = null;
      }
      this.colorSchemePref = stored === 'light' || stored === 'dark' ? stored : 'light dark';
      const meta = document.querySelector('meta[name="color-scheme"]');
      if (meta) meta.setAttribute('content', this.colorSchemePref);
      const sysDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
      this.resolvedDark =
        this.colorSchemePref === 'dark' || (this.colorSchemePref === 'light dark' && sysDark);
    },

    toggleColorScheme() {
      const sysDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
      const target = this.resolvedDark ? 'light' : 'dark';
      const sysCurrent = sysDark ? 'dark' : 'light';
      try {
        if (target === sysCurrent) {
          localStorage.removeItem(SCHEME_KEY);
        } else {
          localStorage.setItem(SCHEME_KEY, target);
        }
      } catch {
        // ignore
      }
      this.syncColorScheme();
    },

    // --- Role & Navigation ---
    switchRole(nextRole) {
      this.role = nextRole;
      this.validateRoleTab();
      this.saveState();
      this.pushToast(
        nextRole === 'OWNER'
          ? 'Mode Owner/Adik aktif: Laporan, Histori Laci & HPP terbuka.'
          : 'Mode Karyawan aktif: HPP & Perkiraan Laci disembunyikan.'
      );
    },

    validateRoleTab() {
      if (this.role === 'STAFF') {
        if (!['beranda', 'transaksi', 'laci', 'barang'].includes(this.activeTab)) {
          this.activeTab = 'beranda';
        }
      } else if (!['beranda', 'transaksi', 'laci', 'barang', 'laporan'].includes(this.activeTab)) {
        this.activeTab = 'beranda';
      }
    },

    // --- Wise 2-Step Full-Screen Transaction Flow ---
    openNewTransaction() {
      this.txStep = 1;
      this.checkoutError = '';
      this.openDialog('txDialog');
      this.$nextTick(() => this.$refs.searchInput?.focus());
    },

    closeTxDialog() {
      this.txStep = 1;
      this.checkoutError = '';
      this.closeDialog('txDialog');
    },

    goToPayStep() {
      if (this.cart.length === 0) return;
      this.payMethod = 'CASH';
      this.cashReceivedInput = String(this.cartTotal);
      this.dpAmountInput = '';
      this.dpMethod = 'CASH';
      this.checkoutError = '';
      this.txStep = 2;
      this.refreshDynamicQris();
    },

    backToStep1() {
      this.checkoutError = '';
      this.txStep = 1;
    },

    // --- Top-Layer Toast & Native Dialog helpers ---
    syncToastPopover() {
      this.$nextTick(() => {
        const host = this.$refs.toastHost;
        if (!host || typeof host.showPopover !== 'function') return;
        try {
          if (this.toasts.length > 0) {
            if (host.matches(':popover-open')) host.hidePopover();
            host.showPopover();
          } else if (host.matches(':popover-open')) {
            host.hidePopover();
          }
        } catch {
          // Graceful fallback
        }
      });
    },

    pushToast(msg) {
      if (!msg) return;
      if (this.toasts.some((t) => t.msg === msg)) {
        this.syncToastPopover();
        return;
      }
      const id = Date.now() + Math.random();
      this.toasts = [...this.toasts.slice(-1), { id, msg }];
      this.liveMessage = msg;
      this.syncToastPopover();
      setTimeout(() => {
        this.toasts = this.toasts.filter((t) => t.id !== id);
        if (this.toasts.length === 0) this.syncToastPopover();
      }, 3600);
    },

    openDialog(refName) {
      this.$nextTick(() => {
        const dlg = this.$refs[refName];
        if (dlg && !dlg.open) dlg.showModal();
      });
    },

    closeDialog(refName) {
      const dlg = this.$refs[refName];
      if (dlg && dlg.open) dlg.close();
    },

    withSubmitLock(fn) {
      if (this.isSubmitting) return;
      this.isSubmitting = true;
      setTimeout(() => {
        try {
          fn();
        } finally {
          this.isSubmitting = false;
        }
      }, 240);
    },

    // --- Computed Helpers ---
    get activeCustomer() {
      return this.customers.find((c) => c.id === Number(this.selectedCustomerId)) || this.customers[0];
    },

    get activeStaticQris() {
      return this.customStaticQris || this.store.staticQris;
    },

    get searchResults() {
      if (!this.searchQuery.trim()) return [];
      return matchCatalog(this.products, this.searchQuery, 6);
    },

    get cartTotal() {
      return this.cart.reduce((sum, it) => sum + Math.round(it.qty * it.unit_price), 0);
    },

    get cartTotalHpp() {
      return this.cart.reduce((sum, it) => sum + Math.round(it.qty * it.unit_hpp), 0);
    },

    get cartPhysicalSummary() {
      return this.formatPhysicalCount(this.cart);
    },

    get cashReceivedNum() {
      return parseRupiahInput(this.cashReceivedInput);
    },

    get cashShortfall() {
      return Math.max(0, this.cartTotal - this.cashReceivedNum);
    },

    get cashChange() {
      return Math.max(0, this.cashReceivedNum - this.cartTotal);
    },

    get dpAmountNum() {
      return parseRupiahInput(this.dpAmountInput);
    },

    get unpaidRemaining() {
      return Math.max(0, this.cartTotal - this.dpAmountNum);
    },

    get staffCashExceedsLimit() {
      return this.role === 'STAFF' && this.cartTotal > this.store.cashApprovalLimit;
    },

    get filteredProducts() {
      const q = this.stockSearchQuery.trim().toLowerCase();
      return this.products.filter((p) => {
        const rackOk = this.rackFilter === 'ALL' || p.rack === this.rackFilter;
        if (!rackOk) return false;
        if (!q) return true;
        return (
          p.sku.toLowerCase().includes(q) ||
          (p.alias || '').toLowerCase().includes(q) ||
          p.name.toLowerCase().includes(q) ||
          p.rack.toLowerCase().includes(q)
        );
      });
    },

    get rackList() {
      const set = new Set(this.products.map((p) => p.rack).filter(Boolean));
      return ['ALL', ...Array.from(set)];
    },

    get filteredOrders() {
      return this.orders
        .filter((o) => {
          if (this.orderFilter === 'OPEN_BILL') {
            return o.status === 'UNPAID' || o.status === 'WAITING_APPROVAL';
          }
          return o.status === this.orderFilter;
        })
        .sort((a, b) => new Date(b.ordered_at) - new Date(a.ordered_at));
    },

    get orderCounts() {
      const c = { PENDING: 0, WAITING_APPROVAL: 0, UNPAID: 0, OPEN_BILL: 0, PAID: 0, VOIDED: 0 };
      for (const o of this.orders) {
        if (c[o.status] !== undefined) c[o.status] += 1;
        if (o.status === 'UNPAID' || o.status === 'WAITING_APPROVAL') c.OPEN_BILL += 1;
      }
      return c;
    },

    get ownerDashboard() {
      const paid = this.orders.filter((o) => o.status === 'PAID');
      const unpaid = this.orders.filter((o) => o.status === 'UNPAID');
      const pending = this.orders.filter((o) => o.status === 'PENDING');
      const waiting = this.orders.filter((o) => o.status === 'WAITING_APPROVAL');
      const voided = this.orders.filter((o) => o.status === 'VOIDED');

      const revenuePaid = paid.reduce((s, o) => s + o.grand_total, 0);
      const hppPaid = paid.reduce((s, o) => s + (o.total_hpp || 0), 0);
      const receivableTotal = unpaid.reduce((s, o) => s + (o.grand_total - o.paid_total), 0);
      const pendingTotal = pending.reduce((s, o) => s + o.grand_total, 0);
      const voidTotal = voided.reduce((s, o) => s + o.grand_total, 0);

      const fastList = [...this.products]
        .filter((p) => p.sales_30d > 0)
        .sort((a, b) => b.sales_30d - a.sales_30d);

      const slowList = [...this.products]
        .filter((p) => p.stock > 0 && p.sales_30d === 0)
        .map((p) => ({ ...p, capital_tied: Math.round(p.stock * p.cost_price) }))
        .sort((a, b) => b.capital_tied - a.capital_tied);

      const lowStockList = [...this.products]
        .filter((p) => p.stock <= p.min_stock)
        .sort((a, b) => a.stock - b.stock);

      const expiringList = [];
      for (const p of this.products) {
        for (const b of p.batches || []) {
          if (b.remaining_qty <= 0) continue;
          const d = daysUntil(b.expiry_date);
          if (d !== null && d <= 30) {
            expiringList.push({
              product_id: p.id,
              sku: p.sku,
              name: p.name,
              rack: p.rack,
              unit: p.base_unit,
              batch_code: b.code,
              expiry_date: b.expiry_date,
              remaining_qty: b.remaining_qty,
              days_left: d,
            });
          }
        }
      }
      expiringList.sort((a, b) => a.days_left - b.days_left);

      return {
        revenuePaid,
        grossProfit: revenuePaid - hppPaid,
        pending,
        pendingTotal,
        waiting,
        unpaid,
        receivableTotal,
        voided,
        voidTotal,
        fastList,
        slowList,
        slowCapitalTotal: slowList.reduce((s, p) => s + p.capital_tied, 0),
        lowStockList,
        expiringList,
        stockAlertCount: lowStockList.length + expiringList.length,
      };
    },

    // --- 7-Day Mobile Bar Chart (0 KB chart library!) ---
    get weeklyChartData() {
      const today = new Date();
      const shortDays = ['Min', 'Sen', 'Sel', 'Rab', 'Kam', 'Jum', 'Sab'];
      const points = DUMMY_PRIOR_6D_TREND.map((item) => {
        const d = new Date(today);
        d.setDate(today.getDate() - item.daysAgo);
        return {
          dayLabel: shortDays[d.getDay()],
          dateLabel: d.toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'short' }),
          revenue: item.revenue,
          profit: item.profit,
          isToday: false,
        };
      });

      points.push({
        dayLabel: 'Hari ini',
        dateLabel: 'Hari ini (Live)',
        revenue: this.ownerDashboard.revenuePaid,
        profit: this.ownerDashboard.grossProfit,
        isToday: true,
      });

      const maxRev = Math.max(1, ...points.map((p) => p.revenue));
      return points.map((p, idx) => ({
        ...p,
        idx,
        heightPct: Math.max(10, Math.round((p.revenue / maxRev) * 100)),
      }));
    },

    get selectedChartDay() {
      const list = this.weeklyChartData;
      return list[this.selectedChartDayIndex] || list[list.length - 1];
    },

    // --- 1-Line Payment Composition Bar ---
    get paymentMix() {
      let cash = 0;
      let qris = 0;
      let receivable = 0;

      for (const o of this.orders) {
        if (o.status === 'VOIDED' || o.status === 'PENDING') continue;
        if (o.status === 'PAID') {
          if (o.payment_method === 'QRIS') qris += o.grand_total;
          else cash += o.grand_total;
        } else if (o.status === 'WAITING_APPROVAL') {
          if (o.payment_method === 'QRIS') qris += o.grand_total;
          else cash += o.grand_total;
        } else if (o.status === 'UNPAID') {
          if (o.paid_total > 0) {
            if (o.payment_method === 'QRIS') qris += o.paid_total;
            else cash += o.paid_total;
          }
          receivable += Math.max(0, o.grand_total - o.paid_total);
        }
      }

      const total = Math.max(1, cash + qris + receivable);
      return {
        cash,
        qris,
        receivable,
        total: cash + qris + receivable,
        cashPct: Math.round((cash / total) * 100),
        qrisPct: Math.round((qris / total) * 100),
        receivablePct: Math.max(0, 100 - Math.round((cash / total) * 100) - Math.round((qris / total) * 100)),
      };
    },

    // --- Formatting & Status Helpers ---
    formatRp,
    formatCompactRp,
    formatTimeHms,
    formatTimeHm,
    formatShortDate,
    formatMinutesAgo,
    daysUntil,

    formatPhysicalCount(items) {
      const kinds = items.length;
      const totalQty = roundQty(items.reduce((s, it) => s + Number(it.qty || 0), 0));
      return `${kinds} Macam · ${totalQty} Item`;
    },

    shiftCashOutTotal(sh) {
      if (!sh || !Array.isArray(sh.movements)) return 0;
      return sh.movements.reduce((s, m) => s + Math.round(Number(m.amount || 0)), 0);
    },

    unitPriceFor(unitObj, qty = 1) {
      return resolveUnitPrice(unitObj, qty, this.activeCustomer).price;
    },

    unitPricingMeta(unitObj, qty = 1) {
      return resolveUnitPrice(unitObj, qty, this.activeCustomer);
    },

    productPriceSummary(p) {
      if (!p || !Array.isArray(p.units) || p.units.length === 0) return '-';
      const unitPrices = p.units.map((u) => `${u.unit} ${formatRp(u.retail_price)}`).join(' · ');
      const wsRules = p.units
        .filter((u) => Number(u.wholesale_price || 0) > 0 && Number(u.wholesale_price) < Number(u.retail_price))
        .map((u) =>
          Number(u.wholesale_min_qty || 0) > 0
            ? `Grosir ≥${u.wholesale_min_qty} ${u.unit}: ${formatRp(u.wholesale_price)}`
            : `Langganan ${u.unit}: ${formatRp(u.wholesale_price)}`
        );
      return wsRules.length > 0 ? `${unitPrices} · ${wsRules[0]}` : unitPrices;
    },

    statusLabel(status) {
      const map = {
        PENDING: 'Antrean',
        WAITING_APPROVAL: 'Cek Mutasi',
        UNPAID: 'Belum Bayar',
        PAID: 'Lunas',
        VOIDED: 'Batal',
      };
      return map[status] || status;
    },

    statusAccentColor(status) {
      const map = {
        PAID: 'var(--status-paid)',
        PENDING: 'var(--status-pending)',
        WAITING_APPROVAL: 'var(--status-verify)',
        UNPAID: 'var(--status-unpaid)',
        VOIDED: 'var(--status-void)',
      };
      return map[status] || 'var(--border-strong)';
    },

    // --- Cart & Quick-Type Actions ---
    onCustomerSelect(customerId) {
      this.selectedCustomerId = Number(customerId);
      this.repriceCart();
      this.saveState();
    },

    repriceCart() {
      this.cart = this.cart.map((item) => {
        const prod = this.products.find((p) => p.id === item.product_id);
        const unitObj = prod?.units.find((u) => u.unit === item.unit);
        if (!unitObj) return item;
        const pricing = this.unitPricingMeta(unitObj, item.qty);
        return {
          ...item,
          units: prod.units,
          unit_price: pricing.price,
          price_reason: pricing.reason,
        };
      });
    },

    submitSearch(e) {
      if (e && (e.isComposing || e.keyCode === 229)) return;
      const results = this.searchResults;
      if (results.length === 0) {
        this.searchShake = true;
        setTimeout(() => {
          this.searchShake = false;
        }, 260);
        return;
      }
      this.addMatchToCart(results[0]);
    },

    addMatchToCart(match) {
      const { product, selectedUnit, qty } = match;
      const hpp = Math.round(product.cost_price * selectedUnit.conversion);
      const existing = this.cart.find(
        (c) => c.product_id === product.id && c.unit === selectedUnit.unit
      );
      if (existing) {
        existing.qty = roundQty(existing.qty + qty);
        const pricing = this.unitPricingMeta(selectedUnit, existing.qty);
        existing.unit_price = pricing.price;
        existing.price_reason = pricing.reason;
        this.cart = [...this.cart];
      } else {
        const nextQty = roundQty(qty);
        const pricing = this.unitPricingMeta(selectedUnit, nextQty);
        this.cart = [
          ...this.cart,
          {
            product_id: product.id,
            sku: product.sku,
            name: product.name,
            rack: product.rack,
            unit: selectedUnit.unit,
            conversion: selectedUnit.conversion,
            qty: nextQty,
            unit_price: pricing.price,
            price_reason: pricing.reason,
            unit_hpp: hpp,
            units: product.units,
          },
        ];
      }
      this.searchQuery = '';
      this.pushToast(`${qty} ${selectedUnit.unit} ${product.name} masuk keranjang.`);
      this.$nextTick(() => this.$refs.searchInput?.focus());
    },

    addProductDirect(product) {
      this.addMatchToCart({
        product,
        selectedUnit: product.units[0],
        qty: 1,
      });
    },

    changeCartItemUnit(index, unitObj) {
      const item = this.cart[index];
      if (!item || !unitObj) return;
      const prod = this.products.find((p) => p.id === item.product_id);
      const pricing = this.unitPricingMeta(unitObj, item.qty);
      item.unit = unitObj.unit;
      item.conversion = unitObj.conversion;
      item.unit_price = pricing.price;
      item.price_reason = pricing.reason;
      item.unit_hpp = Math.round((prod?.cost_price || 0) * unitObj.conversion);
      this.cart = [...this.cart];
    },

    stepCartQty(index, delta) {
      const item = this.cart[index];
      if (!item) return;
      const next = roundQty(item.qty + delta);
      if (next <= 0) {
        this.cart = this.cart.filter((_, i) => i !== index);
      } else {
        item.qty = next;
        const prod = this.products.find((p) => p.id === item.product_id);
        const unitObj = prod?.units.find((u) => u.unit === item.unit);
        if (unitObj) {
          const pricing = this.unitPricingMeta(unitObj, next);
          item.unit_price = pricing.price;
          item.price_reason = pricing.reason;
        }
        this.cart = [...this.cart];
      }
    },

    clearCart() {
      this.cart = [];
      this.queueLabel = '';
      this.editingOrderId = null;
      this.saveState();
    },

    simulateBarcodeScan(code) {
      this.closeDialog('scanDialog');
      this.searchQuery = code;
      const results = this.searchResults;
      if (results.length > 0) {
        this.addMatchToCart(results[0]);
      }
    },

    // --- Quick Add Customer (Anti-bocor: only OWNER can assign Langganan Grosir) ---
    saveQuickCustomer() {
      const name = this.quickCustomerForm.name.trim();
      if (!name) {
        this.pushToast('Nama pelanggan wajib diisi.');
        return;
      }
      const tier =
        this.role === 'OWNER' && this.quickCustomerForm.default_tier === 'WHOLESALE'
          ? 'WHOLESALE'
          : 'RETAIL';
      const nextId = Math.max(0, ...this.customers.map((c) => c.id)) + 1;
      const cust = {
        id: nextId,
        code: name.toUpperCase().replace(/[^A-Z0-9]+/g, '-').slice(0, 16),
        name,
        type: tier === 'WHOLESALE' ? 'WHOLESALE' : 'RETAIL',
        default_tier: tier,
        phone_wa: this.quickCustomerForm.phone_wa.replace(/[^0-9]/g, ''),
      };
      this.customers = [...this.customers, cust];
      this.onCustomerSelect(cust.id);
      this.quickCustomerForm = { name: '', phone_wa: '', default_tier: 'RETAIL' };
      this.closeDialog('customerDialog');
      this.pushToast(`Pelanggan "${cust.name}" tersimpan.`);
    },

    // --- Checkout: Pending, Cash, QRIS, Partial DP/Unpaid ---
    sendCartToQueue() {
      if (this.cart.length === 0) return;
      this.withSubmitLock(() => {
        const order = this.persistOrderRecord({
          status: 'PENDING',
          payment_method: null,
          paid_total: 0,
        });
        this.closeTxDialog();
        this.clearCart();
        this.orderFilter = 'PENDING';
        this.activeTab = 'transaksi';
        this.pushToast(`Order ${order.order_number} disimpan ke Antrean.`);
      });
    },

    setPayMethod(method) {
      this.payMethod = method;
      this.checkoutError = '';
      if (method === 'QRIS') {
        this.refreshDynamicQris();
      }
    },

    switchShortCashToDp() {
      const paidNow = this.cashReceivedNum;
      this.payMethod = 'UNPAID';
      this.dpMethod = 'CASH';
      this.dpAmountInput = paidNow > 0 && paidNow < this.cartTotal ? String(paidNow) : '';
      this.checkoutError = '';
    },

    refreshDynamicQris() {
      if (this.cartTotal <= 0) return;
      try {
        this.dynamicQrisPayload = generateDynamicQris(this.activeStaticQris, this.cartTotal);
        this.qrisMeta = extractQrisMeta(this.dynamicQrisPayload);
        this.$nextTick(() => {
          if (this.$refs.qrisCanvas) {
            renderQrToCanvas(this.$refs.qrisCanvas, this.dynamicQrisPayload, 180);
          }
        });
      } catch (err) {
        this.pushToast(err.message);
      }
    },

    submitCheckout() {
      if (this.cart.length === 0) return;
      this.checkoutError = '';

      if (this.payMethod === 'PENDING') {
        this.sendCartToQueue();
        return;
      }

      if (
        this.payMethod === 'CASH' &&
        this.role === 'STAFF' &&
        !this.staffCashExceedsLimit &&
        this.shift?.status !== 'OPEN'
      ) {
        this.checkoutError = 'Shift laci belum dibuka. Buka laci dulu di menu Laci Kas.';
        return;
      }

      if (this.payMethod === 'CASH' && this.cashReceivedNum < this.cartTotal) {
        this.checkoutError = `Uang tunai kurang ${this.formatRp(this.cashShortfall)}. Tambah uang atau ketuk "Catat sebagai DP" di atas.`;
        return;
      }

      const dpNow = this.payMethod === 'UNPAID' ? this.dpAmountNum : 0;
      if (this.payMethod === 'UNPAID') {
        if (dpNow >= this.cartTotal) {
          this.checkoutError = 'Nominal DP sudah penuh/melebihi total. Pilih metode Tunai atau QRIS untuk Lunas.';
          return;
        }
        if (dpNow > 0 && this.dpMethod === 'CASH' && this.role === 'STAFF' && this.shift?.status !== 'OPEN') {
          this.checkoutError = 'Shift laci belum dibuka untuk menerima DP tunai.';
          return;
        }
      }

      this.withSubmitLock(() => {
        let finalStatus = 'PAID';
        let paidTotal = this.cartTotal;
        let paymentMethod = this.payMethod;

        if (this.payMethod === 'UNPAID') {
          finalStatus = 'UNPAID';
          paidTotal = dpNow;
          paymentMethod = dpNow > 0 ? this.dpMethod : null;
        } else if (this.payMethod === 'QRIS') {
          finalStatus = this.role === 'STAFF' ? 'WAITING_APPROVAL' : 'PAID';
          paidTotal = finalStatus === 'PAID' ? this.cartTotal : 0;
        } else if (this.payMethod === 'CASH' && this.staffCashExceedsLimit) {
          finalStatus = 'WAITING_APPROVAL';
          paidTotal = 0;
        }

        const order = this.persistOrderRecord({
          status: finalStatus,
          payment_method: paymentMethod,
          paid_total: paidTotal,
        });

        this.deductProductStocks(order.items);
        if (finalStatus === 'PAID' && this.payMethod === 'CASH' && this.shift?.status === 'OPEN') {
          this.shift.cash_in_sales = Math.round((this.shift.cash_in_sales || 0) + this.cartTotal);
          this.shift.expected_cash = Math.round(Number(this.shift.expected_cash) + this.cartTotal);
          this.shift = { ...this.shift };
        } else if (finalStatus === 'UNPAID' && dpNow > 0 && this.dpMethod === 'CASH' && this.shift?.status === 'OPEN') {
          this.shift.cash_in_sales = Math.round((this.shift.cash_in_sales || 0) + dpNow);
          this.shift.expected_cash = Math.round(Number(this.shift.expected_cash) + dpNow);
          this.shift = { ...this.shift };
        }

        this.closeTxDialog();
        this.clearCart();
        this.activeReceiptOrder = order;
        this.openDialog('receiptDialog');

        if (finalStatus === 'WAITING_APPROVAL') {
          this.pushToast('Order tersimpan · Menunggu pengecekan Owner.');
        } else if (finalStatus === 'UNPAID') {
          this.pushToast(
            dpNow > 0
              ? `DP ${this.formatRp(dpNow)} tercatat · Sisa piutang ${this.formatRp(order.grand_total - dpNow)}.`
              : `Piutang ${order.order_number} dicatat atas nama ${order.customer_name}.`
          );
        } else {
          this.pushToast(`Transaksi ${order.order_number} lunas.`);
        }
      });
    },

    persistOrderRecord({ status, payment_method, paid_total }) {
      const cust = this.activeCustomer;
      const items = this.cart.map((c) => ({
        product_id: c.product_id,
        sku: c.sku,
        name: c.name,
        unit: c.unit,
        conversion: c.conversion,
        qty: c.qty,
        unit_price: c.unit_price,
        unit_hpp: c.unit_hpp,
        line_total: Math.round(c.qty * c.unit_price),
      }));

      const nowIso = new Date().toISOString();
      if (this.editingOrderId) {
        const idx = this.orders.findIndex((o) => o.id === this.editingOrderId);
        if (idx !== -1) {
          const updated = {
            ...this.orders[idx],
            customer_id: cust.id,
            customer_name: cust.name,
            queue_label: this.queueLabel.trim(),
            status,
            price_tier: 'AUTO',
            payment_method,
            grand_total: this.cartTotal,
            paid_total,
            total_hpp: this.cartTotalHpp,
            ordered_at: nowIso,
            items,
          };
          this.orders.splice(idx, 1, updated);
          this.orders = [...this.orders];
          return updated;
        }
      }

      const nextNum = this.orders.length + 101;
      const newOrder = {
        id: Date.now(),
        order_number: `SRB-DEMO-${String(nextNum).padStart(4, '0')}`,
        customer_id: cust.id,
        customer_name: cust.name,
        queue_label: this.queueLabel.trim(),
        status,
        channel: 'POS',
        price_tier: 'AUTO',
        payment_method,
        grand_total: this.cartTotal,
        paid_total,
        total_hpp: this.cartTotalHpp,
        created_by: this.role === 'OWNER' ? 'Owner' : 'Karyawan 1',
        ordered_at: nowIso,
        void_reason: '',
        voided_by: '',
        voided_at: null,
        items,
      };
      this.orders = [newOrder, ...this.orders];
      return newOrder;
    },

    deductProductStocks(items) {
      for (const it of items) {
        const prod = this.products.find((p) => p.id === it.product_id);
        if (!prod) continue;
        const unitObj = prod.units.find((u) => u.unit === it.unit);
        const conv = unitObj ? unitObj.conversion : it.conversion || 1;
        const baseQty = roundQty(it.qty * conv);
        prod.stock = roundQty(Math.max(0, prod.stock - baseQty));
        prod.sales_30d = roundQty((prod.sales_30d || 0) + baseQty);
      }
      this.products = [...this.products];
    },

    restoreProductStocks(items) {
      for (const it of items) {
        const prod = this.products.find((p) => p.id === it.product_id);
        if (!prod) continue;
        const unitObj = prod.units.find((u) => u.unit === it.unit);
        const conv = unitObj ? unitObj.conversion : it.conversion || 1;
        const baseQty = roundQty(it.qty * conv);
        prod.stock = roundQty(prod.stock + baseQty);
      }
      this.products = [...this.products];
    },

    // --- Order Detail Modal & Contextual Actions ---
    openOrderDetail(order) {
      if (!order) return;
      this.activeOrderDetail = order;
      this.openDialog('orderDetailDialog');
    },

    loadPendingToCheckout(order) {
      this.closeDialog('orderDetailDialog');
      this.editingOrderId = order.id;
      this.selectedCustomerId = order.customer_id;
      this.queueLabel = order.queue_label || '';
      this.cart = order.items.map((it) => {
        const prod = this.products.find((p) => p.id === it.product_id);
        const unitObj = prod?.units.find((u) => u.unit === it.unit);
        const pricing = unitObj
          ? this.unitPricingMeta(unitObj, it.qty)
          : { price: it.unit_price, reason: '' };
        return {
          product_id: it.product_id,
          sku: it.sku,
          name: it.name,
          rack: prod?.rack || '-',
          unit: it.unit,
          conversion: unitObj?.conversion || 1,
          qty: it.qty,
          unit_price: pricing.price,
          price_reason: pricing.reason,
          unit_hpp: it.unit_hpp || 0,
          units: prod?.units || [{ unit: it.unit, conversion: 1, retail_price: it.unit_price, wholesale_min_qty: null, wholesale_price: null }],
        };
      });
      this.txStep = 1;
      this.openDialog('txDialog');
      this.pushToast(`Antrean ${order.order_number} dibuka — cek fisik lalu Lanjut Bayar.`);
    },

    approveOrder(order) {
      if (this.role !== 'OWNER' || !order) return;
      this.withSubmitLock(() => {
        order.status = 'PAID';
        order.paid_total = order.grand_total;
        if (order.payment_method === 'CASH' && this.shift?.status === 'OPEN') {
          this.shift.cash_in_sales = Math.round((this.shift.cash_in_sales || 0) + order.grand_total);
          this.shift.expected_cash = Math.round(Number(this.shift.expected_cash) + order.grand_total);
          this.shift = { ...this.shift };
        }
        this.orders = [...this.orders];
        this.closeDialog('orderDetailDialog');
        this.pushToast(`${order.order_number} dikonfirmasi LUNAS.`);
      });
    },

    openInstallmentDialog(order) {
      this.closeDialog('orderDetailDialog');
      this.closeDialog('reportDialog');
      this.installmentTargetOrder = order;
      this.installmentAmount = String(order.grand_total - order.paid_total);
      this.installmentMethod = 'CASH';
      this.installmentError = '';
      this.openDialog('installmentDialog');
    },

    submitInstallment() {
      const order = this.installmentTargetOrder;
      if (!order) return;
      this.installmentError = '';
      const amt = parseRupiahInput(this.installmentAmount);
      const remaining = order.grand_total - order.paid_total;
      if (amt <= 0 || amt > remaining) {
        this.installmentError = `Nominal harus di antara Rp 1 s/d ${this.formatRp(remaining)}.`;
        return;
      }

      this.withSubmitLock(() => {
        if (this.role === 'STAFF' && this.installmentMethod === 'QRIS') {
          order.status = 'WAITING_APPROVAL';
          order.payment_method = 'QRIS';
          this.pushToast('Pelunasan QRIS menunggu pengecekan Owner.');
        } else {
          order.paid_total += amt;
          if (this.installmentMethod === 'CASH' && this.shift?.status === 'OPEN') {
            this.shift.cash_in_sales = Math.round((this.shift.cash_in_sales || 0) + amt);
            this.shift.expected_cash = Math.round(Number(this.shift.expected_cash) + amt);
            this.shift = { ...this.shift };
          }
          if (order.paid_total >= order.grand_total) {
            order.status = 'PAID';
            this.pushToast(`Piutang ${order.order_number} resmi LUNAS.`);
          } else {
            this.pushToast(`Cicilan ${this.formatRp(amt)} tercatat.`);
          }
        }
        this.orders = [...this.orders];
        this.closeDialog('installmentDialog');
      });
    },

    openVoidDialog(order) {
      this.closeDialog('orderDetailDialog');
      this.voidTargetOrder = order;
      this.voidReason = '';
      this.voidShake = false;
      this.openDialog('voidDialog');
    },

    submitVoid() {
      const reason = this.voidReason.trim();
      if (reason.length < 10) {
        this.voidShake = true;
        setTimeout(() => {
          this.voidShake = false;
        }, 260);
        return;
      }

      const order = this.voidTargetOrder;
      if (!order || order.status === 'VOIDED') return;

      this.withSubmitLock(() => {
        const prevStatus = order.status;
        order.status = 'VOIDED';
        order.void_reason = reason;
        order.voided_by = this.role === 'OWNER' ? 'Owner' : 'Karyawan 1';
        order.voided_at = new Date().toISOString();

        if (['PAID', 'UNPAID', 'WAITING_APPROVAL'].includes(prevStatus)) {
          this.restoreProductStocks(order.items);
        }
        if (
          (prevStatus === 'PAID' || prevStatus === 'UNPAID') &&
          order.payment_method === 'CASH' &&
          order.paid_total > 0 &&
          this.shift?.status === 'OPEN'
        ) {
          this.shift.cash_in_sales = Math.max(0, Math.round((this.shift.cash_in_sales || 0) - order.paid_total));
          this.shift.expected_cash = Math.max(0, Math.round(Number(this.shift.expected_cash) - order.paid_total));
          this.shift = { ...this.shift };
        }

        this.orders = [...this.orders];
        this.closeDialog('voidDialog');
        this.pushToast('Transaksi dibatalkan · Alert terkirim ke Owner.');
      });
    },

    // --- Receipt & Print ---
    openReceiptForOrder(order) {
      this.closeDialog('orderDetailDialog');
      this.activeReceiptOrder = order;
      this.openDialog('receiptDialog');
    },

    buildWhatsAppText(order) {
      if (!order) return '';
      const lines = [
        `*${this.store.name}*`,
        this.store.address,
        `Telp: ${this.store.phone}`,
        '--------------------------------',
        `No: ${order.order_number}`,
        `Tgl: ${new Date(order.ordered_at).toLocaleString('id-ID')}`,
        `Pelanggan: ${order.customer_name}`,
        `Status: *${this.statusLabel(order.status).toUpperCase()}*`,
        '--------------------------------',
      ];
      for (const it of order.items) {
        lines.push(`${it.name}`);
        lines.push(`  ${it.qty} ${it.unit} x ${this.formatRp(it.unit_price)} = ${this.formatRp(it.line_total)}`);
      }
      lines.push('--------------------------------');
      lines.push(`*TOTAL: ${this.formatRp(order.grand_total)}*`);
      if (order.status === 'UNPAID') {
        lines.push(`Dibayar: ${this.formatRp(order.paid_total)}`);
        lines.push(`*Sisa Tagihan: ${this.formatRp(order.grand_total - order.paid_total)}*`);
      }
      lines.push('');
      lines.push('Terima kasih sudah berbelanja.');
      return lines.join('\n');
    },

    buildWhatsAppUrl(order) {
      const cust = this.customers.find((c) => c.id === order?.customer_id);
      const phone = cust?.phone_wa || '';
      const text = encodeURIComponent(this.buildWhatsAppText(order));
      return phone ? `https://wa.me/${phone}?text=${text}` : `https://wa.me/?text=${text}`;
    },

    printThermal() {
      window.print();
    },

    // --- Owner: Add New Product (Marker-code alias + optional wholesale/2nd unit, NO mandatory photo) ---
    openAddProductDialog() {
      if (this.role !== 'OWNER') return;
      this.addProductForm = {
        name: '',
        alias: '',
        rack: 'RAK A1',
        unit_name: 'PAK',
        retail_price: '',
        cost_price: '',
        stock: '10',
        min_stock: '5',
        wholesale_min_qty: '',
        wholesale_price: '',
        unit2_name: '',
        unit2_conversion: '',
        unit2_price: '',
        error: '',
      };
      this.openDialog('addProductDialog');
    },

    submitAddProduct() {
      if (this.role !== 'OWNER') return;
      const f = this.addProductForm;
      f.error = '';

      const name = f.name.trim();
      const unitName = (f.unit_name || 'PCS').trim().toUpperCase();
      const retail = parseRupiahInput(f.retail_price);
      const cost = parseRupiahInput(f.cost_price);
      const stock = Math.max(0, roundQty(String(f.stock || '0').replace(',', '.')));
      const minStock = Math.max(0, roundQty(String(f.min_stock || '0').replace(',', '.')));

      if (!name || retail <= 0) {
        f.error = 'Nama barang dan Harga Normal (> Rp 0) wajib diisi.';
        return;
      }

      let wsMin = null;
      let wsPrice = null;
      if (String(f.wholesale_min_qty || '').trim() !== '' || String(f.wholesale_price || '').trim() !== '') {
        wsPrice = parseRupiahInput(f.wholesale_price);
        wsMin = String(f.wholesale_min_qty || '').trim() === ''
          ? null
          : roundQty(String(f.wholesale_min_qty).replace(',', '.'));
        if (wsPrice <= 0 || wsPrice >= retail) {
          f.error = 'Harga grosir harus lebih murah dari harga normal.';
          return;
        }
        if (wsMin !== null && (!Number.isFinite(wsMin) || wsMin < 2)) {
          f.error = 'Minimal beli grosir minimal 2.';
          return;
        }
      }

      const units = [
        {
          unit: unitName,
          conversion: 1,
          barcode: null,
          retail_price: retail,
          wholesale_min_qty: wsMin,
          wholesale_price: wsPrice,
        },
      ];

      if (f.unit2_name.trim() !== '' || String(f.unit2_price || '').trim() !== '') {
        const u2Name = f.unit2_name.trim().toUpperCase();
        const u2Conv = roundQty(String(f.unit2_conversion || '0').replace(',', '.'));
        const u2Price = parseRupiahInput(f.unit2_price);
        if (!u2Name || u2Conv <= 1 || u2Price <= 0) {
          f.error = 'Untuk satuan kedua, isi nama satuan (mis. DUS), isi (> 1), dan harga jualnya.';
          return;
        }
        units.push({
          unit: u2Name,
          conversion: u2Conv,
          barcode: null,
          retail_price: u2Price,
          wholesale_min_qty: null,
          wholesale_price: null,
        });
      }

      const nextId = Math.max(0, ...this.products.map((p) => p.id)) + 1;
      const skuBase = name
        .toUpperCase()
        .replace(/[^A-Z0-9]+/g, '-')
        .replace(/^-|-$/g, '')
        .slice(0, 12);

      const newProd = {
        id: nextId,
        sku: `${skuBase || 'BRG'}-${nextId}`,
        alias: f.alias.trim(),
        name,
        rack: (f.rack || 'RAK A1').trim().toUpperCase(),
        base_unit: unitName,
        stock,
        min_stock: minStock,
        cost_price: cost,
        track_expiry: false,
        sales_30d: 0,
        batches: [],
        units,
      };

      this.products = [newProd, ...this.products];
      this.closeDialog('addProductDialog');
      this.pushToast(`Barang "${newProd.name}" berhasil ditambahkan.`);
    },

    // --- Owner: Optional Price, Wholesale & Marker-Alias Editor ---
    openPriceRuleDialog(product) {
      if (this.role !== 'OWNER' || !product) return;
      this.priceRuleProductId = product.id;
      this.priceRuleProductName = product.name;
      this.priceRuleAlias = product.alias || '';
      this.priceRuleError = '';
      this.priceRuleUnits = product.units.map((u) => ({
        unit: u.unit,
        conversion: u.conversion,
        barcode: u.barcode || null,
        retail_price: String(u.retail_price ?? ''),
        wholesale_min_qty: u.wholesale_min_qty ? String(u.wholesale_min_qty) : '',
        wholesale_price: u.wholesale_price ? String(u.wholesale_price) : '',
      }));
      this.openDialog('priceRuleDialog');
    },

    savePriceRules() {
      if (this.role !== 'OWNER') return;
      const prod = this.products.find((p) => p.id === this.priceRuleProductId);
      if (!prod) return;
      this.priceRuleError = '';

      const updatedUnits = [];
      for (const row of this.priceRuleUnits) {
        const retail = parseRupiahInput(row.retail_price);
        if (retail <= 0) {
          this.priceRuleError = `Harga normal satuan ${row.unit} wajib diisi > 0.`;
          return;
        }
        const wsMinRaw = String(row.wholesale_min_qty || '').trim();
        const wsPriceRaw = String(row.wholesale_price || '').trim();
        let wsMin = null;
        let wsPrice = null;

        if (wsMinRaw !== '' || wsPriceRaw !== '') {
          wsPrice = parseRupiahInput(wsPriceRaw);
          wsMin = wsMinRaw === '' ? null : roundQty(wsMinRaw.replace(',', '.'));
          if (wsPrice <= 0 || wsPrice >= retail) {
            this.priceRuleError = `Harga grosir ${row.unit} harus lebih murah dari harga normal (${this.formatRp(retail)}).`;
            return;
          }
          if (wsMin !== null && (!Number.isFinite(wsMin) || wsMin < 2)) {
            this.priceRuleError = `Minimal beli grosir ${row.unit} minimal 2 (atau kosongkan jika khusus langganan).`;
            return;
          }
        }

        updatedUnits.push({
          unit: row.unit,
          conversion: row.conversion,
          barcode: row.barcode,
          retail_price: retail,
          wholesale_min_qty: wsMin,
          wholesale_price: wsPrice,
        });
      }

      prod.alias = this.priceRuleAlias.trim();
      prod.units = updatedUnits;
      this.products = [...this.products];
      this.repriceCart();
      this.saveState();
      this.closeDialog('priceRuleDialog');
      this.pushToast(`Aturan harga "${prod.name}" diperbarui.`);
    },

    // --- Stock-In (Owner Only) ---
    openStockInDialog(product = null) {
      if (this.role !== 'OWNER') return;
      const target = product || this.products[0];
      this.stockInForm = {
        product_id: target.id,
        qty: '',
        unit_cost: String(target.cost_price),
        expiry_date: '',
        error: '',
      };
      this.openDialog('stockInDialog');
    },

    get stockInSelectedProduct() {
      return this.products.find((p) => p.id === Number(this.stockInForm.product_id)) || null;
    },

    submitStockIn() {
      const prod = this.stockInSelectedProduct;
      const qty = roundQty(String(this.stockInForm.qty || '0').replace(',', '.'));
      this.stockInForm.error = '';
      if (!prod || qty <= 0) {
        this.stockInForm.error = 'Pilih barang & isi jumlah masuk > 0.';
        return;
      }
      this.withSubmitLock(() => {
        prod.stock = roundQty(prod.stock + qty);
        const newCost = parseRupiahInput(this.stockInForm.unit_cost);
        if (newCost > 0) prod.cost_price = newCost;
        if (prod.track_expiry && this.stockInForm.expiry_date) {
          prod.batches = [
            ...(prod.batches || []),
            {
              code: `IN-${Date.now().toString().slice(-4)}`,
              expiry_date: this.stockInForm.expiry_date,
              remaining_qty: qty,
            },
          ];
        }
        this.products = [...this.products];
        this.closeDialog('stockInDialog');
        this.pushToast(`+${qty} ${prod.base_unit} ${prod.name} tersimpan.`);
      });
    },

    // --- Laci Kas (Clean Modal Flow + Histori Shift Harian) ---
    openOpenShiftDialog() {
      this.openShiftForm = { pic_name: 'Karyawan 1', opening_cash: '200000' };
      this.openDialog('openShiftDialog');
    },

    openCashOutDialog() {
      this.movementForm = {
        amount: '',
        notes: '',
        proof_data_url: null,
        proof_label: '',
        proof_size_kb: 0,
        compressing: false,
        error: '',
      };
      if (this.$refs.proofFileInput) this.$refs.proofFileInput.value = '';
      this.openDialog('cashOutDialog');
    },

    openCloseShiftDialog() {
      this.closeShiftForm = { actual_cash: '', error: '' };
      this.openDialog('closeShiftDialog');
    },

    openShiftDetail(sh) {
      if (this.role !== 'OWNER' || !sh) return;
      this.activeShiftDetail = sh;
      this.openDialog('shiftDetailDialog');
    },

    async handleProofFileChange(event) {
      const file = event.target?.files?.[0];
      if (!file) return;
      this.movementForm.compressing = true;
      this.movementForm.error = '';
      try {
        const res = await compressImageToWebp(file, 960, 0.75);
        this.movementForm.proof_data_url = res.dataUrl;
        this.movementForm.proof_label = res.label;
        this.movementForm.proof_size_kb = res.sizeKb;
      } catch (err) {
        this.movementForm.error = err.message;
      } finally {
        this.movementForm.compressing = false;
      }
    },

    submitCashMovement() {
      if (this.shift?.status !== 'OPEN') {
        this.movementForm.error = 'Shift laci belum dibuka.';
        return;
      }
      const amount = parseRupiahInput(this.movementForm.amount);
      const notes = this.movementForm.notes.trim();
      if (amount <= 0 || notes.length < 3) {
        this.movementForm.error = 'Isi nominal > 0 dan keterangan kas keluar.';
        return;
      }
      if (!this.movementForm.proof_data_url) {
        this.movementForm.error = 'Lampirkan foto bukti nota (otomatis dikompres WebP).';
        return;
      }

      this.withSubmitLock(() => {
        const mv = {
          id: Date.now(),
          type: 'CASH_OUT',
          amount,
          notes,
          actor: this.role === 'OWNER' ? 'Owner' : this.shift.pic_name,
          created_at: new Date().toISOString(),
          proof_label: this.movementForm.proof_label,
          proof_size_kb: this.movementForm.proof_size_kb,
          proof_data_url: this.movementForm.proof_data_url,
        };
        this.shift.expected_cash = Math.max(0, Math.round(this.shift.expected_cash - amount));
        this.shift.movements = [mv, ...(this.shift.movements || [])];
        this.shift = { ...this.shift };

        this.closeDialog('cashOutDialog');
        this.pushToast(`Kas keluar ${this.formatRp(amount)} & foto WebP (${mv.proof_size_kb} KB) tercatat.`);
      });
    },

    submitOpenShift() {
      const opening = parseRupiahInput(this.openShiftForm.opening_cash);
      this.withSubmitLock(() => {
        this.shift = {
          id: Date.now(),
          status: 'OPEN',
          pic_name: this.openShiftForm.pic_name.trim() || 'Karyawan 1',
          opening_cash: opening,
          cash_in_sales: 0,
          expected_cash: opening,
          actual_cash: null,
          variance: null,
          opened_at: new Date().toISOString(),
          closed_at: null,
          movements: [],
        };
        this.lastClosedSummary = null;
        this.closeDialog('openShiftDialog');
        this.pushToast(`Laci dibuka · PIC ${this.shift.pic_name}.`);
      });
    },

    submitCloseShift() {
      if (this.shift?.status !== 'OPEN') return;
      this.closeShiftForm.error = '';
      if (String(this.closeShiftForm.actual_cash || '').trim() === '') {
        this.closeShiftForm.error = 'Masukkan hasil hitung fisik uang laci.';
        return;
      }
      const actual = parseRupiahInput(this.closeShiftForm.actual_cash);
      this.withSubmitLock(() => {
        const expected = Math.round(this.shift.expected_cash);
        const variance = actual - expected;
        const closedShift = {
          ...clone(this.shift),
          status: 'CLOSED',
          actual_cash: actual,
          variance,
          closed_at: new Date().toISOString(),
        };

        this.shift = closedShift;
        this.shiftHistory = [closedShift, ...this.shiftHistory];
        this.lastClosedSummary = {
          pic_name: closedShift.pic_name,
          expected_cash: expected,
          actual_cash: actual,
          variance,
          closed_at: closedShift.closed_at,
        };

        this.closeDialog('closeShiftDialog');
        this.pushToast(
          this.role === 'STAFF'
            ? 'Laci ditutup · Setoran fisik terkirim ke Owner.'
            : `Laci ditutup · ${variance === 0 ? 'PAS' : 'Selisih ' + this.formatRp(variance)}.`
        );
      });
    },

    // --- Owner Reports & QRIS Settings ---
    openReportDrilldown(key) {
      this.activeReportKey = key;
      this.openDialog('reportDialog');
    },

    openQrisSettings() {
      this.qrisSettingsInput = this.customStaticQris || '';
      this.qrisSettingsError = '';
      this.openDialog('qrisSettingsDialog');
    },

    saveCustomStaticQris() {
      const val = this.qrisSettingsInput.trim();
      if (!val) {
        this.customStaticQris = '';
        this.saveState();
        this.closeDialog('qrisSettingsDialog');
        this.pushToast('QRIS dikembalikan ke data dummy bawaan.');
        return;
      }
      const check = validateQrisPayload(val);
      if (!check.valid) {
        this.qrisSettingsError = check.error;
        return;
      }
      this.customStaticQris = val;
      this.saveState();
      this.closeDialog('qrisSettingsDialog');
      const meta = extractQrisMeta(val);
      this.pushToast(`QRIS "${meta.merchantName}" disimpan lokal di browser ini.`);
    },
  };
}

if (typeof window !== 'undefined') {
  if (window.Alpine) {
    window.Alpine.data('serambiPos', createPosApp);
  } else {
    document.addEventListener('alpine:init', () => {
      window.Alpine.data('serambiPos', createPosApp);
    });
  }
}

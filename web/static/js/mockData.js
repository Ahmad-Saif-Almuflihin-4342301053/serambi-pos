/**
 * 100% DUMMY / FICTIONAL DATA for Serambi POS Public Open-Source Prototype (Issue #6).
 * Includes a complete 30-day realistic dataset (~30 SKUs, ~42 orders across 1 month,
 * and 6-day cash shift history) so Owners can test pagination, search, charts, and CSV export.
 * Strictly contains NO real store names, NO real customer/supplier names, NO real SKUs or QRIS data.
 */
import { crc16Ccitt } from './qrisEmvco.js';

function buildDummyStaticQris() {
  const merchant26 = '0013ID.CO.DEMO.0101189360000000123456780208123456780303UMI';
  const qris51 = '0014ID.CO.QRIS.WWW0215ID10200000000010303UMI';
  const tags = [
    ['00', '01'],
    ['01', '11'],
    ['26', merchant26],
    ['51', qris51],
    ['52', '5411'],
    ['53', '360'],
    ['58', 'ID'],
    ['59', 'TOKO SERAMBI BERKAH'],
    ['60', 'KOTA CONTOH'],
    ['61', '12345'],
    ['62', '0703A01'],
  ];
  const body =
    tags.map(([k, v]) => `${k}${String(v.length).padStart(2, '0')}${v}`).join('') + '6304';
  return body + crc16Ccitt(body);
}

function addDaysIso(daysFromNow) {
  const d = new Date();
  d.setDate(d.getDate() + daysFromNow);
  return d.toISOString().slice(0, 10);
}

function minutesAgoIso(mins) {
  return new Date(Date.now() - mins * 60_000).toISOString();
}

function dayAtTimeIso(daysAgo, hour = 10, minute = 0) {
  const d = new Date();
  d.setDate(d.getDate() - daysAgo);
  d.setHours(hour, minute, 15, 0);
  return d.toISOString();
}

export const DUMMY_STORE = Object.freeze({
  name: 'TOKO SERAMBI BERKAH',
  address: 'Jl. Melati No. 12, Kec. Contoh, Kab. Maju',
  phone: '081200001111',
  staticQris: buildDummyStaticQris(),
  cashApprovalLimit: 500000,
  cashDropLimit: 1500000,
});

export const DUMMY_CUSTOMERS = [
  { id: 1, code: 'UMUM', name: 'Pembeli Umum', type: 'RETAIL', default_tier: 'RETAIL', phone_wa: '' },
  { id: 2, code: 'DAPUR-MELATI', name: 'Dapur Melati', type: 'B2B', default_tier: 'WHOLESALE', phone_wa: '6281200002222' },
  { id: 3, code: 'WARUNG-MAJU', name: 'Warung Maju', type: 'WHOLESALE', default_tier: 'WHOLESALE', phone_wa: '6281200003333' },
  { id: 4, code: 'SARI-CATERING', name: 'Bu Sari Catering', type: 'B2B', default_tier: 'WHOLESALE', phone_wa: '6281200004444' },
  { id: 5, code: 'TOKO-KUE-RINA', name: 'Toko Kue Rina', type: 'WHOLESALE', default_tier: 'WHOLESALE', phone_wa: '6281200005555' },
  { id: 6, code: 'KANTIN-HARAPAN', name: 'Kantin Harapan', type: 'B2B', default_tier: 'WHOLESALE', phone_wa: '6281200006666' },
  {
    id: 7,
    code: 'SPPG-DAPUR',
    name: 'SPPG Dapur Sehat',
    type: 'B2B',
    default_tier: 'CUSTOM',
    phone_wa: '6281200007777',
    price_markup_pct: 10,
    custom_prices: { '1:SLOP': 18500 },
  },
];

export const DUMMY_PRODUCTS = [
  {
    id: 1,
    sku: 'CUP-120ML',
    alias: 'cup kotak, 120ml',
    name: 'Cup Puding 120ml Kotak',
    rack: 'RAK A1',
    base_unit: 'PCS',
    stock: 2400,
    min_stock: 500,
    cost_price: 260,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'SLOP', conversion: 50, barcode: '8990001000011', retail_price: 16500, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'DUS', conversion: 1000, barcode: '8990001000012', retail_price: 315000, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'PCS', conversion: 1, barcode: null, retail_price: 400, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 2,
    sku: 'MIKA-2C',
    alias: '2c, mika kue',
    name: 'Mika Kue 2C Bening',
    rack: 'RAK L1',
    base_unit: 'PAK',
    stock: 24,
    min_stock: 10,
    cost_price: 36500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: '8990001000021', retail_price: 42000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 3,
    sku: 'PLK-BOYO-1KG',
    alias: 'boyo 1kg, pp 1kg',
    name: 'Plastik PP 1kg Tebal',
    rack: 'RAK A1',
    base_unit: 'PAK',
    stock: 14,
    min_stock: 20,
    cost_price: 5800,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'PAK', conversion: 1, barcode: '8990001000031', retail_price: 7500, wholesale_min_qty: 10, wholesale_price: 6800 },
      { unit: 'BAL', conversion: 20, barcode: null, retail_price: 135000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 4,
    sku: 'KOPI-SACHET',
    alias: 'kopi susu',
    name: 'Kopi Sachet Susu Renteng',
    rack: 'ETALASE A1',
    base_unit: 'PCS',
    stock: 180,
    min_stock: 60,
    cost_price: 1150,
    track_expiry: true,
    is_active: true,
    batches: [
      { code: 'KP-2601', expiry_date: addDaysIso(11), remaining_qty: 80 },
      { code: 'KP-2605', expiry_date: addDaysIso(95), remaining_qty: 100 },
    ],
    units: [
      { unit: 'RENTENG', conversion: 10, barcode: '8990001000041', retail_price: 14500, wholesale_min_qty: 5, wholesale_price: 13500 },
      { unit: 'DUS', conversion: 120, barcode: '8990001000042', retail_price: 158000, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'PCS', conversion: 1, barcode: null, retail_price: 1500, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 5,
    sku: 'GULA-PASIR',
    alias: 'gula putih',
    name: 'Gula Pasir Putih Curah',
    rack: 'RAK A1',
    base_unit: 'KG',
    stock: 85.5,
    min_stock: 25,
    cost_price: 15200,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'GL-2602', expiry_date: addDaysIso(150), remaining_qty: 85.5 }],
    units: [
      { unit: 'KG', conversion: 1, barcode: null, retail_price: 17500, wholesale_min_qty: 5, wholesale_price: 16500 },
      { unit: 'SAK', conversion: 50, barcode: null, retail_price: 810000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 6,
    sku: 'NUGGET-500',
    alias: 'nugget 500',
    name: 'Nugget Ayam Crispy 500g',
    rack: 'FREEZER',
    base_unit: 'PAK',
    stock: 9,
    min_stock: 12,
    cost_price: 26500,
    track_expiry: true,
    is_active: true,
    batches: [
      { code: 'NG-EX1', expiry_date: addDaysIso(4), remaining_qty: 4, unit_cost: 26500, notes: 'Freezer atas · jual dulu' },
      { code: 'NG-EX2', expiry_date: addDaysIso(45), remaining_qty: 5, unit_cost: 27200, notes: 'Freezer bawah' },
    ],
    units: [{ unit: 'PAK', conversion: 1, barcode: '8990001000061', retail_price: 33000, wholesale_min_qty: 5, wholesale_price: 30500 }],
  },
  {
    id: 7,
    sku: 'SOSIS-SAPI',
    alias: 'sosis bakar',
    name: 'Sosis Sapi Bakar 1kg',
    rack: 'FREEZER',
    base_unit: 'PAK',
    stock: 6,
    min_stock: 8,
    cost_price: 44000,
    track_expiry: true,
    is_active: true,
    batches: [
      { code: 'SS-OLD', expiry_date: addDaysIso(-3), remaining_qty: 2, unit_cost: 44000, notes: 'Perlu ditarik dari freezer' },
      { code: 'SS-NEW', expiry_date: addDaysIso(24), remaining_qty: 4, unit_cost: 45500, notes: 'Freezer belakang' },
    ],
    units: [{ unit: 'PAK', conversion: 1, barcode: '8990001000071', retail_price: 53000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 8,
    sku: 'ROKOK-A',
    alias: 'mild 16',
    name: 'Rokok Filter Mild 16',
    rack: 'RAK ROKOK',
    base_unit: 'BUNGKUS',
    stock: 42,
    min_stock: 20,
    cost_price: 27500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'BUNGKUS', conversion: 1, barcode: '8990001000081', retail_price: 31000, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'SLOP', conversion: 10, barcode: '8990001000082', retail_price: 298000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 9,
    sku: 'ROKOK-B',
    alias: 'kretek 12',
    name: 'Rokok Kretek Merah 12',
    rack: 'RAK ROKOK',
    base_unit: 'BUNGKUS',
    stock: 8,
    min_stock: 15,
    cost_price: 14800,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'BUNGKUS', conversion: 1, barcode: '8990001000091', retail_price: 17000, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'SLOP', conversion: 10, barcode: null, retail_price: 162000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 10,
    sku: 'GELAS-220ML',
    alias: 'gelas aqua, 220ml',
    name: 'Gelas Plastik 220ml Bening',
    rack: 'RAK A1',
    base_unit: 'SLOP',
    stock: 56,
    min_stock: 20,
    cost_price: 9200,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'SLOP', conversion: 1, barcode: '8990001000101', retail_price: 12000, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'DUS', conversion: 40, barcode: '8990001000102', retail_price: 450000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 11,
    sku: 'KRESEK-HD24',
    alias: 'kresek 24 putih',
    name: 'Kantong Kresek Putih 24',
    rack: 'RAK L1',
    base_unit: 'PAK',
    stock: 35,
    min_stock: 15,
    cost_price: 6800,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'PAK', conversion: 1, barcode: null, retail_price: 9000, wholesale_min_qty: 5, wholesale_price: 8000 },
      { unit: 'IKAT', conversion: 5, barcode: null, retail_price: 40000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 12,
    sku: 'MARGARIN-250',
    alias: 'mentega 250',
    name: 'Margarin Serbaguna 250g',
    rack: 'ETALASE A1',
    base_unit: 'PCS',
    stock: 19,
    min_stock: 10,
    cost_price: 7800,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'MG-2603', expiry_date: addDaysIso(22), remaining_qty: 19 }],
    units: [{ unit: 'PCS', conversion: 1, barcode: '8990001000121', retail_price: 10000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 13,
    sku: 'TEH-CELUP',
    alias: 'teh melati',
    name: 'Teh Melati Celup Isi 25',
    rack: 'ETALASE A1',
    base_unit: 'BOX',
    stock: 38,
    min_stock: 5,
    cost_price: 6500,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'TH-2601', expiry_date: addDaysIso(120), remaining_qty: 38 }],
    units: [{ unit: 'BOX', conversion: 1, barcode: '8990001000131', retail_price: 8500, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 14,
    sku: 'LAKBAN-BENING',
    alias: 'isolasi bening',
    name: 'Lakban Bening 45mm x 90y',
    rack: 'RAK L1',
    base_unit: 'ROL',
    stock: 48,
    min_stock: 10,
    cost_price: 9500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'ROL', conversion: 1, barcode: '8990001000141', retail_price: 12500, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'SLOP', conversion: 6, barcode: null, retail_price: 70000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 15,
    sku: 'TISU-WAJAH',
    alias: 'tisu 250',
    name: 'Tisu Wajah 250 Sheet 2-Ply',
    rack: 'RAK L1',
    base_unit: 'PAK',
    stock: 30,
    min_stock: 6,
    cost_price: 8900,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'PAK', conversion: 1, barcode: '8990001000151', retail_price: 12000, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'LUSIN', conversion: 12, barcode: null, retail_price: 132000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 16,
    sku: 'TPG-SGT-1KG',
    alias: 'segitiga, sgt, terigu',
    name: 'Tepung Terigu Segitiga 1kg',
    rack: 'RAK A1',
    base_unit: 'KG',
    stock: 46,
    min_stock: 15,
    cost_price: 11200,
    track_expiry: true,
    is_active: true,
    batches: [
      { code: 'TP-OLD', expiry_date: addDaysIso(25), remaining_qty: 10, unit_cost: 11200, notes: 'Rak depan · stok lama' },
      { code: 'TP-NEW', expiry_date: addDaysIso(120), remaining_qty: 36, unit_cost: 12100, notes: 'Gudang belakang · stok baru' },
    ],
    units: [
      { unit: 'KG', conversion: 1, barcode: null, retail_price: 13500, wholesale_min_qty: 5, wholesale_price: 12800 },
      { unit: 'SAK', conversion: 25, barcode: null, retail_price: 310000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 17,
    sku: 'MIKA-3A',
    alias: '3a, mika 3a',
    name: 'Mika Kue 3A Bening',
    rack: 'RAK L1',
    base_unit: 'PAK',
    stock: 34,
    min_stock: 10,
    cost_price: 22500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 27000, wholesale_min_qty: 5, wholesale_price: 25500 }],
  },
  {
    id: 18,
    sku: 'MIKA-4X',
    alias: '4x, mika 4x',
    name: 'Mika Kue 4X Mini',
    rack: 'RAK L1',
    base_unit: 'PAK',
    stock: 42,
    min_stock: 10,
    cost_price: 17000,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 21000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 19,
    sku: 'PLK-PP-500G',
    alias: 'pp setengah, pp 1/2',
    name: 'Plastik PP 1/2kg Bening',
    rack: 'RAK A1',
    base_unit: 'PAK',
    stock: 60,
    min_stock: 15,
    cost_price: 4900,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 6500, wholesale_min_qty: 10, wholesale_price: 5800 }],
  },
  {
    id: 20,
    sku: 'KRESEK-HD15',
    alias: 'kresek 15',
    name: 'Kantong Kresek Putih 15',
    rack: 'RAK L1',
    base_unit: 'PAK',
    stock: 52,
    min_stock: 15,
    cost_price: 4200,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 5500, wholesale_min_qty: 10, wholesale_price: 5000 }],
  },
  {
    id: 21,
    sku: 'SEDOTAN-HYG',
    alias: 'sedotan bungkus',
    name: 'Sedotan Steril Hitam',
    rack: 'RAK A1',
    base_unit: 'PAK',
    stock: 30,
    min_stock: 10,
    cost_price: 8500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 11000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 22,
    sku: 'THINWALL-500',
    alias: 'kotak makan 500',
    name: 'Thinwall Persegi 500ml (25pcs)',
    rack: 'RAK B2',
    base_unit: 'PAK',
    stock: 44,
    min_stock: 12,
    cost_price: 19500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [
      { unit: 'PAK', conversion: 1, barcode: null, retail_price: 24000, wholesale_min_qty: 5, wholesale_price: 22500 },
      { unit: 'DUS', conversion: 20, barcode: null, retail_price: 430000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 23,
    sku: 'THINWALL-750',
    alias: 'kotak makan 750',
    name: 'Thinwall Persegi 750ml (25pcs)',
    rack: 'RAK B2',
    base_unit: 'PAK',
    stock: 28,
    min_stock: 10,
    cost_price: 23500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 28500, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 24,
    sku: 'STEROFOAM-BBR',
    alias: 'gabus bubur',
    name: 'Styrofoam Bubur Polos (100pcs)',
    rack: 'RAK B2',
    base_unit: 'BAL',
    stock: 18,
    min_stock: 6,
    cost_price: 33000,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'BAL', conversion: 1, barcode: null, retail_price: 39000, wholesale_min_qty: 3, wholesale_price: 37000 }],
  },
  {
    id: 25,
    sku: 'MINYAK-1L',
    alias: 'minyak bantal',
    name: 'Minyak Goreng Kemasan 1L',
    rack: 'ETALASE A1',
    base_unit: 'PCS',
    stock: 36,
    min_stock: 12,
    cost_price: 16200,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'MY-2603', expiry_date: addDaysIso(160), remaining_qty: 36 }],
    units: [
      { unit: 'PCS', conversion: 1, barcode: null, retail_price: 18500, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'DUS', conversion: 12, barcode: null, retail_price: 214000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
  {
    id: 26,
    sku: 'MESES-COKLAT',
    alias: 'meses 250',
    name: 'Meses Coklat Klasik 250g',
    rack: 'ETALASE A1',
    base_unit: 'PAK',
    stock: 22,
    min_stock: 8,
    cost_price: 8400,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'MS-2602', expiry_date: addDaysIso(90), remaining_qty: 22 }],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 11000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 27,
    sku: 'SUSU-KENTAL',
    alias: 'skm putih, kental manis',
    name: 'Kental Manis Kaleng 370g',
    rack: 'ETALASE A1',
    base_unit: 'PCS',
    stock: 40,
    min_stock: 12,
    cost_price: 10800,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'SK-2604', expiry_date: addDaysIso(110), remaining_qty: 40 }],
    units: [{ unit: 'PCS', conversion: 1, barcode: null, retail_price: 13000, wholesale_min_qty: 6, wholesale_price: 12200 }],
  },
  {
    id: 28,
    sku: 'KEJU-CHEDDAR',
    alias: 'keju 165',
    name: 'Keju Cheddar Olahan 165g',
    rack: 'FREEZER',
    base_unit: 'PCS',
    stock: 15,
    min_stock: 6,
    cost_price: 12500,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'KJ-2601', expiry_date: addDaysIso(42), remaining_qty: 15 }],
    units: [{ unit: 'PCS', conversion: 1, barcode: null, retail_price: 15500, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 29,
    sku: 'BAKSO-SAPI',
    alias: 'bakso 50',
    name: 'Bakso Sapi Isi 50butir',
    rack: 'FREEZER',
    base_unit: 'PAK',
    stock: 11,
    min_stock: 8,
    cost_price: 38000,
    track_expiry: true,
    is_active: true,
    batches: [{ code: 'BK-2601', expiry_date: addDaysIso(19), remaining_qty: 11 }],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 46000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 30,
    sku: 'KERTAS-NASI',
    alias: 'kertas coklat, minyak nasi',
    name: 'Kertas Minyak Bungkus Nasi (250lbr)',
    rack: 'RAK B2',
    base_unit: 'PAK',
    stock: 27,
    min_stock: 8,
    cost_price: 20500,
    track_expiry: false,
    is_active: true,
    batches: [],
    units: [{ unit: 'PAK', conversion: 1, barcode: null, retail_price: 25000, wholesale_min_qty: null, wholesale_price: null }],
  },
  {
    id: 31,
    sku: 'KRM-REPACK-1KG',
    alias: 'krm, krimer, avi',
    name: 'Krimer Bubuk Repack 1kg',
    rack: 'RAK A1',
    base_unit: 'KG',
    stock: 22,
    min_stock: 10,
    cost_price: 33500,
    track_expiry: true,
    is_active: true,
    batches: [
      { code: 'KRM-2601', expiry_date: addDaysIso(42), remaining_qty: 22, unit_cost: 33500, notes: 'Plastik repack 1kg · spidol krm/avi' },
    ],
    units: [
      { unit: 'KG', conversion: 1, barcode: null, retail_price: 37700, wholesale_min_qty: null, wholesale_price: null },
      { unit: 'ZAK', conversion: 25, barcode: null, retail_price: 930000, wholesale_min_qty: null, wholesale_price: null },
    ],
  },
];

function escapeSvgText(str) {
  return String(str || '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;');
}

function makeDummyProductThumb(p) {
  const paletteByRack = {
    FREEZER: ['#E0F2FE', '#0369A1', '#0C4A6E'],
    'RAK L1': ['#ECFDF5', '#047857', '#064E3B'],
    'ETALASE A1': ['#FEF3C7', '#B45309', '#78350F'],
    'RAK ROKOK': ['#F3F4F6', '#374151', '#111827'],
    'RAK B2': ['#F5F3FF', '#6D28D9', '#4C1D95'],
  };
  const [bg, accent, ink] = paletteByRack[p.rack] || ['#EAF7E1', '#163300', '#163300'];
  const marker = (p.alias || p.sku).split(',')[0].trim().slice(0, 12).toUpperCase();
  const shortTitle = p.name.slice(0, 22);
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 180">` +
    `<rect width="240" height="180" rx="18" fill="${bg}"/>` +
    `<rect x="16" y="16" width="88" height="24" rx="12" fill="${accent}" fill-opacity="0.14"/>` +
    `<text x="60" y="32" text-anchor="middle" font-family="ui-monospace,monospace" font-size="11" font-weight="700" fill="${accent}">${escapeSvgText(p.rack)}</text>` +
    `<rect x="28" y="58" width="184" height="58" rx="14" fill="#FFFFFF" fill-opacity="0.92" stroke="${accent}" stroke-opacity="0.22" stroke-width="2"/>` +
    `<text x="120" y="95" text-anchor="middle" font-family="system-ui,sans-serif" font-size="22" font-weight="800" fill="${ink}">${escapeSvgText(marker)}</text>` +
    `<text x="120" y="144" text-anchor="middle" font-family="system-ui,sans-serif" font-size="12" font-weight="700" fill="${ink}" fill-opacity="0.85">${escapeSvgText(shortTitle)}</text>` +
    `<text x="120" y="162" text-anchor="middle" font-family="ui-monospace,monospace" font-size="10" fill="${accent}" fill-opacity="0.8">${escapeSvgText(p.sku)}</text>` +
    `</svg>`;
  return `data:image/svg+xml;utf8,${encodeURIComponent(svg)}`;
}

for (const prod of DUMMY_PRODUCTS) {
  if (!prod.photo_url) prod.photo_url = makeDummyProductThumb(prod);
  if (Array.isArray(prod.batches)) {
    prod.batches = prod.batches.map((b) => ({
      code: b.code,
      expiry_date: b.expiry_date,
      remaining_qty: b.remaining_qty,
      unit_cost: Number.isFinite(Number(b.unit_cost)) ? Number(b.unit_cost) : prod.cost_price,
      notes: b.notes || '',
      received_at: b.received_at || dayAtTimeIso(12, 9, 0),
    }));
  }
}

export const DUMMY_INITIAL_WRITEOFFS = [];
export const DUMMY_INITIAL_PRICE_ALERTS = [];

function findProd(id) {
  return DUMMY_PRODUCTS.find((p) => p.id === id);
}

function makeOrderItem(prodId, unitName, qty, useWholesale = false) {
  const prod = findProd(prodId);
  const unitObj = prod.units.find((u) => u.unit === unitName) || prod.units[0];
  const price =
    useWholesale && unitObj.wholesale_price && unitObj.wholesale_price < unitObj.retail_price
      ? unitObj.wholesale_price
      : unitObj.retail_price;
  const unitHpp = Math.round(prod.cost_price * unitObj.conversion);
  return {
    product_id: prod.id,
    sku: prod.sku,
    name: prod.name,
    unit: unitObj.unit,
    conversion: unitObj.conversion,
    qty,
    unit_price: price,
    unit_hpp: unitHpp,
    line_total: Math.round(qty * price),
  };
}

function buildOrder({
  id,
  num,
  customerId,
  queueLabel = '',
  status = 'PAID',
  channel = 'POS',
  paymentMethod = 'CASH',
  paidTotal = null,
  createdBy = 'Karyawan 1',
  orderedAt,
  items,
  voidReason = '',
  voidedBy = '',
  voidedAt = null,
}) {
  const cust = DUMMY_CUSTOMERS.find((c) => c.id === customerId) || DUMMY_CUSTOMERS[0];
  const grandTotal = items.reduce((s, it) => s + it.line_total, 0);
  const totalHpp = items.reduce((s, it) => s + Math.round(it.qty * it.unit_hpp), 0);
  const resolvedPaid =
    paidTotal !== null ? paidTotal : status === 'PAID' ? grandTotal : 0;

  return {
    id,
    order_number: `SRB-DEMO-${String(num).padStart(4, '0')}`,
    customer_id: cust.id,
    customer_name: cust.name,
    queue_label: queueLabel,
    status,
    channel,
    price_tier: 'AUTO',
    payment_method: paymentMethod,
    grand_total: grandTotal,
    paid_total: resolvedPaid,
    total_hpp: totalHpp,
    created_by: createdBy,
    ordered_at: orderedAt,
    void_reason: voidReason,
    voided_by: voidedBy,
    voided_at: voidedAt,
    items,
  };
}

// Deterministic 1-month order book covering Hari Ini + 29 past days
export const DUMMY_INITIAL_ORDERS = [
  // === TODAY (Hari Ini — consistent with DUMMY_INITIAL_SHIFT opening +450k CASH -25k cash out = 625k) ===
  buildOrder({
    id: 145,
    num: 145,
    customerId: 1,
    queueLabel: 'Ibu Kerudung Biru',
    status: 'PENDING',
    channel: 'POS',
    paymentMethod: null,
    createdBy: 'Karyawan 2',
    orderedAt: minutesAgoIso(7),
    items: [
      makeOrderItem(2, 'PAK', 2),
      makeOrderItem(1, 'SLOP', 3),
      makeOrderItem(3, 'PAK', 1),
      makeOrderItem(11, 'PAK', 1),
    ],
  }),
  buildOrder({
    id: 144,
    num: 144,
    customerId: 2,
    queueLabel: 'Order WA Pagi',
    status: 'WAITING_APPROVAL',
    channel: 'WHATSAPP',
    paymentMethod: 'QRIS',
    createdBy: 'Karyawan 1',
    orderedAt: minutesAgoIso(22),
    items: [makeOrderItem(1, 'DUS', 1)],
  }),
  buildOrder({
    id: 143,
    num: 143,
    customerId: 4,
    status: 'PAID',
    channel: 'POS',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 1',
    orderedAt: minutesAgoIso(95),
    items: [makeOrderItem(10, 'DUS', 1)], // Rp 450.000 CASH today!
  }),
  buildOrder({
    id: 142,
    num: 142,
    customerId: 5,
    queueLabel: 'Order Bahan Kue',
    status: 'PAID',
    channel: 'POS',
    paymentMethod: 'QRIS',
    createdBy: 'Karyawan 1',
    orderedAt: minutesAgoIso(140),
    items: [makeOrderItem(16, 'SAK', 1), makeOrderItem(12, 'PCS', 5)], // Rp 360.000 QRIS today!
  }),
  buildOrder({
    id: 141,
    num: 141,
    customerId: 1,
    status: 'VOIDED',
    channel: 'POS',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 1',
    orderedAt: minutesAgoIso(52),
    items: [makeOrderItem(6, 'PAK', 2)],
    voidReason: 'Pembeli batal ambil karena mencari ukuran lebih besar',
    voidedBy: 'Karyawan 1',
    voidedAt: minutesAgoIso(49),
  }),

  // === YESTERDAY (1 day ago — Shift id=5: Cash 580k + QRIS 395k) ===
  buildOrder({
    id: 140,
    num: 140,
    customerId: 3,
    status: 'PAID',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 2',
    orderedAt: dayAtTimeIso(1, 15, 20),
    items: [makeOrderItem(8, 'SLOP', 1), makeOrderItem(22, 'PAK', 5, true), makeOrderItem(3, 'PAK', 10, true)],
  }),
  buildOrder({
    id: 139,
    num: 139,
    customerId: 1,
    status: 'PAID',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 2',
    orderedAt: dayAtTimeIso(1, 11, 10),
    items: [makeOrderItem(17, 'PAK', 3), makeOrderItem(18, 'PAK', 2), makeOrderItem(30, 'PAK', 2)],
  }),
  buildOrder({
    id: 138,
    num: 138,
    customerId: 2,
    status: 'PAID',
    paymentMethod: 'QRIS',
    createdBy: 'Karyawan 2',
    orderedAt: dayAtTimeIso(1, 9, 45),
    items: [makeOrderItem(5, 'KG', 10, true), makeOrderItem(25, 'DUS', 1)],
  }),

  // === PAST 2..7 DAYS ===
  buildOrder({
    id: 137,
    num: 137,
    customerId: 6,
    status: 'PAID',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 1',
    orderedAt: dayAtTimeIso(2, 16, 15),
    items: [makeOrderItem(22, 'DUS', 1), makeOrderItem(21, 'PAK', 4), makeOrderItem(24, 'BAL', 3, true)],
  }),
  buildOrder({
    id: 136,
    num: 136,
    customerId: 5,
    status: 'PAID',
    paymentMethod: 'QRIS',
    createdBy: 'Karyawan 1',
    orderedAt: dayAtTimeIso(2, 10, 30),
    items: [makeOrderItem(16, 'KG', 10, true), makeOrderItem(26, 'PAK', 6), makeOrderItem(27, 'PCS', 12, true)],
  }),
  buildOrder({
    id: 135,
    num: 135,
    customerId: 1,
    status: 'PAID',
    paymentMethod: 'CASH',
    createdBy: 'Owner',
    orderedAt: dayAtTimeIso(3, 14, 5),
    items: [makeOrderItem(4, 'DUS', 1), makeOrderItem(9, 'SLOP', 2), makeOrderItem(19, 'PAK', 10, true)],
  }),
  buildOrder({
    id: 134,
    num: 134,
    customerId: 3,
    queueLabel: 'Bon Rokok & Kopi',
    status: 'UNPAID',
    paymentMethod: 'CASH',
    paidTotal: 100000,
    createdBy: 'Owner',
    orderedAt: dayAtTimeIso(4, 13, 10),
    items: [makeOrderItem(8, 'SLOP', 1), makeOrderItem(4, 'RENTENG', 2, true)],
  }),
  buildOrder({
    id: 133,
    num: 133,
    customerId: 4,
    status: 'PAID',
    paymentMethod: 'QRIS',
    createdBy: 'Karyawan 1',
    orderedAt: dayAtTimeIso(4, 9, 50),
    items: [makeOrderItem(5, 'SAK', 1), makeOrderItem(23, 'PAK', 8), makeOrderItem(20, 'PAK', 10, true)],
  }),
  buildOrder({
    id: 132,
    num: 132,
    customerId: 1,
    status: 'PAID',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 2',
    orderedAt: dayAtTimeIso(5, 17, 25),
    items: [makeOrderItem(28, 'PCS', 6), makeOrderItem(29, 'PAK', 4), makeOrderItem(6, 'PAK', 5, true)],
  }),
  buildOrder({
    id: 131,
    num: 131,
    customerId: 2,
    status: 'PAID',
    paymentMethod: 'QRIS',
    createdBy: 'Karyawan 2',
    orderedAt: dayAtTimeIso(5, 11, 40),
    items: [makeOrderItem(1, 'DUS', 2), makeOrderItem(10, 'SLOP', 15)],
  }),
  buildOrder({
    id: 130,
    num: 130,
    customerId: 6,
    status: 'PAID',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 1',
    orderedAt: dayAtTimeIso(6, 15, 0),
    items: [makeOrderItem(25, 'DUS', 2), makeOrderItem(30, 'PAK', 6), makeOrderItem(11, 'IKAT', 4)],
  }),
  buildOrder({
    id: 129,
    num: 129,
    customerId: 1,
    status: 'VOIDED',
    paymentMethod: 'CASH',
    createdBy: 'Karyawan 2',
    orderedAt: dayAtTimeIso(6, 12, 15),
    items: [makeOrderItem(7, 'PAK', 1)],
    voidReason: 'Salah ketik barang oleh kasir, nota diganti yang baru',
    voidedBy: 'Karyawan 2',
    voidedAt: dayAtTimeIso(6, 12, 18),
  }),

  // === WEEKS 2..4 OF THE MONTH (Days 8..29 ago — full monthly sales picture!) ===
  buildOrder({ id: 128, num: 128, customerId: 5, status: 'PAID', paymentMethod: 'QRIS', createdBy: 'Owner', orderedAt: dayAtTimeIso(8, 10, 20), items: [makeOrderItem(16, 'SAK', 2), makeOrderItem(12, 'PCS', 10), makeOrderItem(26, 'PAK', 8)] }),
  buildOrder({ id: 127, num: 127, customerId: 2, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Karyawan 1', orderedAt: dayAtTimeIso(9, 14, 15), items: [makeOrderItem(1, 'DUS', 2), makeOrderItem(22, 'PAK', 10, true), makeOrderItem(21, 'PAK', 6)] }),
  buildOrder({ id: 126, num: 126, customerId: 4, status: 'UNPAID', paymentMethod: null, paidTotal: 0, createdBy: 'Owner', orderedAt: dayAtTimeIso(10, 16, 40), items: [makeOrderItem(24, 'BAL', 5, true), makeOrderItem(25, 'DUS', 1)] }),
  buildOrder({ id: 125, num: 125, customerId: 3, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Karyawan 2', orderedAt: dayAtTimeIso(11, 11, 5), items: [makeOrderItem(8, 'SLOP', 2), makeOrderItem(9, 'SLOP', 3), makeOrderItem(4, 'RENTENG', 10, true)] }),
  buildOrder({ id: 124, num: 124, customerId: 1, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Karyawan 1', orderedAt: dayAtTimeIso(12, 9, 30), items: [makeOrderItem(2, 'PAK', 6), makeOrderItem(17, 'PAK', 5, true), makeOrderItem(18, 'PAK', 4)] }),
  buildOrder({ id: 123, num: 123, customerId: 6, status: 'PAID', paymentMethod: 'QRIS', createdBy: 'Karyawan 1', orderedAt: dayAtTimeIso(13, 13, 45), items: [makeOrderItem(10, 'DUS', 2), makeOrderItem(30, 'PAK', 10), makeOrderItem(19, 'PAK', 12, true)] }),
  buildOrder({ id: 122, num: 122, customerId: 2, status: 'PAID', paymentMethod: 'QRIS', createdBy: 'Owner', orderedAt: dayAtTimeIso(15, 10, 15), items: [makeOrderItem(5, 'SAK', 1), makeOrderItem(16, 'KG', 15, true), makeOrderItem(27, 'PCS', 18, true)] }),
  buildOrder({ id: 121, num: 121, customerId: 1, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Karyawan 2', orderedAt: dayAtTimeIso(16, 15, 50), items: [makeOrderItem(6, 'PAK', 6, true), makeOrderItem(29, 'PAK', 5), makeOrderItem(28, 'PCS', 8)] }),
  buildOrder({ id: 120, num: 120, customerId: 4, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Karyawan 1', orderedAt: dayAtTimeIso(18, 11, 20), items: [makeOrderItem(3, 'BAL', 2), makeOrderItem(11, 'PAK', 12, true), makeOrderItem(20, 'PAK', 15, true)] }),
  buildOrder({ id: 119, num: 119, customerId: 5, status: 'PAID', paymentMethod: 'QRIS', createdBy: 'Karyawan 2', orderedAt: dayAtTimeIso(19, 14, 10), items: [makeOrderItem(2, 'PAK', 8), makeOrderItem(12, 'PCS', 12), makeOrderItem(26, 'PAK', 10)] }),
  buildOrder({ id: 118, num: 118, customerId: 3, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Owner', orderedAt: dayAtTimeIso(21, 9, 40), items: [makeOrderItem(8, 'BUNGKUS', 20), makeOrderItem(4, 'DUS', 2), makeOrderItem(25, 'PCS', 10)] }),
  buildOrder({ id: 117, num: 117, customerId: 2, status: 'PAID', paymentMethod: 'QRIS', createdBy: 'Karyawan 1', orderedAt: dayAtTimeIso(23, 16, 5), items: [makeOrderItem(1, 'DUS', 3), makeOrderItem(22, 'PAK', 12, true), makeOrderItem(23, 'PAK', 10)] }),
  buildOrder({ id: 116, num: 116, customerId: 1, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Karyawan 2', orderedAt: dayAtTimeIso(25, 13, 30), items: [makeOrderItem(16, 'SAK', 1), makeOrderItem(5, 'KG', 20, true), makeOrderItem(19, 'PAK', 15, true)] }),
  buildOrder({ id: 115, num: 115, customerId: 6, status: 'PAID', paymentMethod: 'QRIS', createdBy: 'Owner', orderedAt: dayAtTimeIso(27, 10, 55), items: [makeOrderItem(10, 'DUS', 2), makeOrderItem(24, 'BAL', 4, true), makeOrderItem(30, 'PAK', 8)] }),
  buildOrder({ id: 114, num: 114, customerId: 4, status: 'PAID', paymentMethod: 'CASH', createdBy: 'Karyawan 1', orderedAt: dayAtTimeIso(28, 15, 25), items: [makeOrderItem(3, 'BAL', 1), makeOrderItem(11, 'IKAT', 6), makeOrderItem(21, 'PAK', 8)] }),
];

export const DUMMY_INITIAL_SHIFT = {
  id: 6,
  status: 'OPEN',
  pic_name: 'Karyawan 1',
  opening_cash: 200000,
  cash_in_sales: 450000, // Matches order #143 (Bu Sari Catering CASH today)
  expected_cash: 625000, // 200k modal + 450k tunai hari ini - 25k kas keluar
  actual_cash: null,
  variance: null,
  opened_at: minutesAgoIso(180),
  closed_at: null,
  movements: [
    {
      id: 1,
      type: 'CASH_OUT',
      amount: 25000,
      notes: 'Beli galon & lakban operasional toko',
      actor: 'Karyawan 1',
      created_at: minutesAgoIso(120),
      proof_label: 'demo-nota-64kb.webp',
      proof_size_kb: 64,
      proof_data_url: null,
    },
  ],
};

// Matches real orders in DUMMY_INITIAL_ORDERS for days 1..4 ago!
export const DUMMY_SHIFT_HISTORY = [
  {
    id: 5,
    days_ago: 1,
    status: 'CLOSED',
    pic_name: 'Karyawan 2',
    opening_cash: 200000,
    cash_in_sales: 659000, // Order #140 (479k) + #139 (180k)
    qris_in_sales: 379000, // Order #138 (separated from cash drawer!)
    expected_cash: 814000, // 200k + 659k - 45k
    actual_cash: 804000,
    variance: -10000,
    opened_at: dayAtTimeIso(1, 8, 0),
    closed_at: dayAtTimeIso(1, 20, 30),
    movements: [
      {
        id: 21,
        type: 'CASH_OUT',
        amount: 45000,
        notes: 'Bayar ongkir kuli angkut tepung 10 sak',
        actor: 'Karyawan 2',
        created_at: dayAtTimeIso(1, 13, 20),
        proof_label: 'nota-ongkir-52kb.webp',
        proof_size_kb: 52,
        proof_data_url: null,
      },
    ],
  },
  {
    id: 4,
    days_ago: 2,
    status: 'CLOSED',
    pic_name: 'Karyawan 1',
    opening_cash: 200000,
    cash_in_sales: 585000, // Order #137
    qris_in_sales: 340400, // Order #136
    expected_cash: 755000, // 200k + 585k - 30k
    actual_cash: 755000,
    variance: 0,
    opened_at: dayAtTimeIso(2, 8, 5),
    closed_at: dayAtTimeIso(2, 20, 15),
    movements: [
      {
        id: 11,
        type: 'CASH_OUT',
        amount: 30000,
        notes: 'Beli bensin kurir antar order SPPG',
        actor: 'Karyawan 1',
        created_at: dayAtTimeIso(2, 14, 10),
        proof_label: 'nota-bensin-48kb.webp',
        proof_size_kb: 48,
        proof_data_url: null,
      },
    ],
  },
  {
    id: 3,
    days_ago: 3,
    status: 'CLOSED',
    pic_name: 'Owner',
    opening_cash: 200000,
    cash_in_sales: 540000, // Order #135
    qris_in_sales: 0,
    expected_cash: 740000,
    actual_cash: 740000,
    variance: 0,
    opened_at: dayAtTimeIso(3, 8, 0),
    closed_at: dayAtTimeIso(3, 20, 0),
    movements: [],
  },
  {
    id: 2,
    days_ago: 4,
    status: 'CLOSED',
    pic_name: 'Owner',
    opening_cash: 200000,
    cash_in_sales: 100000, // DP Order #134
    qris_in_sales: 1088000, // Order #133
    expected_cash: 280000, // 200k + 100k - 20k
    actual_cash: 280000,
    variance: 0,
    opened_at: dayAtTimeIso(4, 8, 0),
    closed_at: dayAtTimeIso(4, 20, 10),
    movements: [
      {
        id: 12,
        type: 'CASH_OUT',
        amount: 20000,
        notes: 'Beli lakban packing & pulpen kasir',
        actor: 'Owner',
        created_at: dayAtTimeIso(4, 15, 0),
        proof_label: 'nota-atk-38kb.webp',
        proof_size_kb: 38,
        proof_data_url: null,
      },
    ],
  },
];

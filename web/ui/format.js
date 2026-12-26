// DOM-free half of the UI kit: state, numbers, Jalali dates, words, CSV, Code 128. Tested by ../ui.test.mjs.

export const state = { user: null, permissions: new Set(), settings: {}, lookups: {}, token: '' };

export const can = permission => !permission || state.permissions.has(permission);

/** Persian/Arabic digits → Latin digits. */
export const latin = text => String(text ?? '').replace(/[۰-۹]/g, d => d.charCodeAt(0) - 0x6f0).replace(/[٠-٩]/g, d => d.charCodeAt(0) - 0x660);

/** Arabic ي/ك to Persian, digits to Latin, half-space to space, single spaces. Keeps letter case. */
export const norm = text => latin(text).replace(/[يى]/g, 'ی').replace(/ك/g, 'ک').replace(/ة|ۀ/g, 'ه').replace(/[أإ]/g, 'ا')
  .replace(/[\u200c\u00a0]/g, ' ').replace(/[\u200e\u200f\u0640]/g, '').replace(/\s+/g, ' ').trim();

// ---------- Jalali (Borkowski break years; same algorithm as internal/core/util.go) ----------
const BREAKS = [-61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181, 1210, 1635, 2060, 2097, 2192, 2262, 2324, 2394, 2456, 3178];
const div = (a, b) => Math.trunc(a / b);
const MONTHS = ['فروردین', 'اردیبهشت', 'خرداد', 'تیر', 'مرداد', 'شهریور', 'مهر', 'آبان', 'آذر', 'دی', 'بهمن', 'اسفند'];
const DAY = 86400000;
const pad = (n, w = 2) => String(n).padStart(w, '0');
const isoMs = iso => {
  const m = /^(\d{4})-(\d\d)-(\d\d)/.exec(iso ?? '');
  if (!m) return NaN;
  const t = Date.UTC(+m[1], m[2] - 1, +m[3]);
  return new Date(t).getUTCDate() === +m[3] ? t : NaN;
};
const msISO = ms => new Date(ms).toISOString().slice(0, 10);

function jalCal(jy) {
  let leapJ = -14, jp = BREAKS[0], jump = 0;
  for (const jm of BREAKS.slice(1)) {
    jump = jm - jp;
    if (jy < jm) break;
    leapJ += div(jump, 33) * 8 + div(jump % 33, 4);
    jp = jm;
  }
  let n = jy - jp;
  const gy = jy + 621;
  leapJ += div(n, 33) * 8 + div(n % 33 + 3, 4);
  if (jump % 33 === 4 && jump - n === 4) leapJ++;
  const march = 20 + leapJ - (div(gy, 4) - div((div(gy, 100) + 1) * 3, 4) - 150);
  if (jump - n < 6) n += -jump + div(jump + 4, 33) * 33;
  return { leap: ((n + 1) % 33 - 1) % 4 === 0, start: Date.UTC(gy, 2, march) };
}

export const jalali = {
  isLeap: jy => jalCal(jy).leap,
  monthLength: (jy, jm) => jm <= 6 ? 31 : jm <= 11 || jalCal(jy).leap ? 30 : 29,
  /** (1405, 10, 5) → '2026-12-26' */
  toISO: (jy, jm, jd) => msISO(jalCal(jy).start + ((jm - 1) * 31 - Math.max(0, jm - 7) + jd - 1) * DAY),
  /** '2026-12-26' → [1405, 10, 5], which also has .jy .jm .jd; null when the text is not a date. */
  fromISO(iso) {
    const t = isoMs(iso);
    if (isNaN(t)) return null;
    let jy = new Date(t).getUTCFullYear() - 621, d = (t - jalCal(jy).start) / DAY;
    if (d < 0) d = (t - jalCal(--jy).start) / DAY;
    const [jm, jd] = d < 186 ? [div(d, 31) + 1, d % 31 + 1] : [div(d - 186, 30) + 7, (d - 186) % 30 + 1];
    return Object.assign([jy, jm, jd], { jy, jm, jd });
  },
  /** ISO → 1405/10/05, whatever the display setting: for input boxes, files and exports. */
  text: iso => { const j = jalali.fromISO(iso); return j ? `${j.jy}/${pad(j.jm)}/${pad(j.jd)}` : ''; },
  monthRange: (jy, jm) => [jalali.toISO(jy, jm, 1), jalali.toISO(jy, jm, jalali.monthLength(jy, jm))],
  yearRange: jy => [jalali.toISO(jy, 1, 1), jalali.monthRange(jy, 12)[1]],
  /** Local date of this computer as ISO. */
  today() { const d = new Date(); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; },
  monthName: m => MONTHS[m - 1] ?? '',
  addDays: (iso, n) => msISO(isoMs(iso) + n * DAY),
  /** Same Jalali day n months later, cut to the month's last day. */
  addMonths(iso, n) {
    const [jy, jm, jd] = jalali.fromISO(iso), i = jy * 12 + jm - 1 + n, y = div(i, 12), m = i % 12 + 1;
    return jalali.toISO(y, m, Math.min(jd, jalali.monthLength(y, m)));
  },
  /** 0 = شنبه … 6 = جمعه */
  weekday: iso => (new Date(isoMs(iso)).getUTCDay() + 1) % 7,
  /** Typed text → ISO: 1405/10/05, 14051005, 05/10/05, 10/05 (this year), 05 (this month), ۱۴۰۵/۱۰/۰۵, 2026-12-26. null when not a date. */
  parse(text) {
    let s = latin(text).trim();
    if (/^\d{8}$/.test(s)) s = `${s.slice(0, 4)}/${s.slice(4, 6)}/${s.slice(6)}`;
    if (!/^\d+([^\d]+\d+){0,2}$/.test(s)) return null;
    const p = s.split(/\D+/).map(Number), now = jalali.fromISO(jalali.today());
    let [y, m, d] = [...now.slice(0, 3 - p.length), ...p];
    if (y > 1900) return isNaN(isoMs(`${pad(y, 4)}-${pad(m)}-${pad(d)}`)) ? null : `${y}-${pad(m)}-${pad(d)}`;
    if (y < 100) y += y <= 50 ? 1400 : 1300;
    return y >= 1200 && y <= 1600 && m >= 1 && m <= 12 && d >= 1 && d <= jalali.monthLength(y, m) ? jalali.toISO(y, m, d) : null;
  },
};

// ---------- numbers ----------
const LRM = '\u200e'; // keeps the minus sign on the left of the digits inside right-to-left text
const none = v => v === null || v === undefined || v === '' || Number.isNaN(Number(v));
const signed = (neg, text) => neg && /[1-9]/.test(text) ? `${LRM}−${text}` : text;
const group = n => Math.trunc(n).toLocaleString('en-US');
// Exact decimal text of |v| / 10^digits, zeros trimmed.
const scaled = (v, digits) => {
  const a = Math.round(Math.abs(v)), k = 10 ** digits, frac = pad(a % k, digits).replace(/0+$/, '');
  return group(a / k) + (frac ? '.' + frac : '');
};
const isRial = () => state.settings.currency === 'rial';

/** Name of the display currency. */
export const moneyUnit = () => isRial() ? 'ریال' : 'تومان';
/** How many decimal places a wire value has behind it, by type. */
export const wireDigits = type => ({ money: isRial() ? 0 : 1, qty: 3, percent: 2 })[type] ?? 0;
// The setting «شکل تاریخ»: 1405/10/05 or 5 دی 1405. U+2067…U+2069 keep the words in order inside left-to-right cells.
const dateText = iso => {
  const j = state.settings.date_format === 'jalali_text' && jalali.fromISO(iso);
  return j ? `\u2067${j.jd} ${MONTHS[j.jm - 1]} ${j.jy}\u2069` : jalali.text(iso);
};

export const fmt = {
  /** Rial → text in the display currency. Empty string for null. */
  money(rial, { unit = false } = {}) {
    if (none(rial)) return '';
    const v = Number(rial), whole = isRial() || state.settings.decimals === '0';
    const text = signed(v < 0, isRial() ? group(Math.abs(v)) : whole ? group(Math.round(Math.abs(v) / 10)) : scaled(v, 1));
    return unit ? `${text} ${moneyUnit()}` : text;
  },
  qty: q => none(q) ? '' : signed(q < 0, scaled(q, 3)),
  percent: bp => none(bp) ? '' : signed(bp < 0, scaled(bp, 2)) + '٪',
  num: n => none(n) ? '' : signed(n < 0, Math.abs(Number(n)).toLocaleString('en-US', { maximumFractionDigits: 3 })),
  /** ISO → 1405/10/05, or 5 دی 1405 by the setting date_format */
  date: dateText,
  /** '2026-12-26 14:30:00' → 1405/10/05 14:30 */
  dateTime: ts => ts ? `${dateText(ts)} ${String(ts).slice(11, 16)}`.trim() : '',
  /** ISO → شنبه ۵ دی ۱۴۰۵ */
  dateLong(iso) {
    const j = jalali.fromISO(iso);
    return j ? `${['شنبه', 'یکشنبه', 'دوشنبه', 'سه‌شنبه', 'چهارشنبه', 'پنجشنبه', 'جمعه'][jalali.weekday(iso)]} ${j.jd} ${MONTHS[j.jm - 1]} ${j.jy}` : '';
  },
};

/** Typed decimal text ('1,250.5', '۱۲۵۰٫۵') → integer scaled by 10^digits, or null. Exact: no floating point. */
export function parseScaled(text, digits) {
  const m = /^([-−]?)(\d*)(?:\.(\d*))?$/.exec(cleanNumber(text));
  if (!m || !(m[2] || m[3])) return null;
  const n = Number((m[2] || '0') + (m[3] ?? '').slice(0, digits).padEnd(digits, '0'));
  return m[1] && n ? -n : n;
}
/** Latin digits, '.' as decimal mark, separators removed. */
export const cleanNumber = text => latin(text).replace(/[٫/]/g, '.').replace(/−/g, '-').replace(/[^\d.-]/g, '');
/** Integer scaled by 10^digits → '1,250.5' for an input box. */
export const scaledText = (v, digits) => none(v) ? '' : (v < 0 ? '-' : '') + scaled(v, digits);

const ONES = ['', 'یک', 'دو', 'سه', 'چهار', 'پنج', 'شش', 'هفت', 'هشت', 'نه', 'ده', 'یازده', 'دوازده', 'سیزده', 'چهارده', 'پانزده', 'شانزده', 'هفده', 'هجده', 'نوزده'];
const TENS = ['', '', 'بیست', 'سی', 'چهل', 'پنجاه', 'شصت', 'هفتاد', 'هشتاد', 'نود'];
const HUNDREDS = ['', 'یکصد', 'دویست', 'سیصد', 'چهارصد', 'پانصد', 'ششصد', 'هفتصد', 'هشتصد', 'نهصد'];
const SCALES = ['', ' هزار', ' میلیون', ' میلیارد', ' تریلیون', ' کوادریلیون'];
/** 1250 → 'یک هزار و دویست و پنجاه' */
export function numberInWords(n) {
  if (!n) return 'صفر';
  const parts = [];
  for (let i = 0, r = Math.abs(n); r > 0; i++, r = Math.floor(r / 1000)) {
    const t = r % 1000, u = t % 100;
    const words = [HUNDREDS[div(t, 100)], ...(u < 20 ? [ONES[u]] : [TENS[div(u, 10)], ONES[u % 10]])].filter(Boolean);
    if (t) parts.unshift(words.join(' و ') + SCALES[i]);
  }
  return (n < 0 ? 'منفی ' : '') + parts.join(' و ');
}
/** Rial → words with the display currency: 'دوازده هزار و پانصد تومان'. */
export function amountInWords(rial) {
  const v = Math.round(Number(rial) || 0);
  if (isRial()) return `${numberInWords(v)} ریال`;
  const toman = div(v, 10), rest = Math.abs(v % 10);
  if (!rest) return `${numberInWords(toman)} تومان`;
  return toman ? `${numberInWords(toman)} تومان و ${ONES[rest]} ریال` : `${numberInWords(v)} ریال`;
}

// ---------- export ----------
/** Wire value → plain value a spreadsheet can use: money in the display currency, Jalali dates, 1.5 for quantity. */
export function plainValue(v, type) {
  if (v === null || v === undefined) return '';
  if (type === 'date') return jalali.text(v);
  if (type === 'datetime') return v ? `${jalali.text(v)} ${String(v).slice(11, 16)}`.trim() : '';
  return ['money', 'qty', 'percent'].includes(type) && v !== '' && !isNaN(v) ? Number(v) / 10 ** wireDigits(type) : v;
}
export function csvText(columns, rows) {
  const cell = v => {
    let s = String(v ?? '');
    if (typeof v === 'string' && /^([=@\t\r]|[+-][^\d])/.test(s)) s = "'" + s; // a spreadsheet would run it as a formula
    return /[",\r\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
  };
  return '\ufeff' + [columns.map(c => c.label), ...rows.map(r => columns.map((c, i) => plainValue(r[i], c.type)))].map(r => r.map(cell).join(',')).join('\r\n');
}

// ---------- Code 128 ----------
const C128 = ('212222222122222221121223121322131222122213122312132212221213221312231212112232122132122231113222123122123221223211221132221231' +
  '213212223112312131311222321122321221312212322112322211212123212321232121111323131123131321112313132113132311211313231113231311' +
  '112133112331132131113123113321133121313121211331231131213113213311213131311123311321331121312113312311332111314111221411431111' +
  '111224111422121124121421141122141221112214112412122114122411142112142211241211221114413111241112134111111242121142121241114212' +
  '124112124211411212421112421211212141214121412121111143111341131141114113114311411113411311113141114131311141411131211412211214' +
  '211232').match(/.{6}/g);
/** Bar and space widths in modules, starting with a bar; '' when nothing can be encoded. */
export function code128(text) {
  const s = latin(text).replace(/[^\x20-\x7e]/g, '');
  if (!s) return '';
  const even = /^\d{4,}$/.test(s) ? s.length - s.length % 2 : 0;
  const codes = even
    ? [105, ...s.slice(0, even).match(/../g).map(Number), ...(even < s.length ? [100, s.charCodeAt(even) - 32] : [])]
    : [104, ...[...s].map(c => c.charCodeAt(0) - 32)];
  codes.push(codes.reduce((sum, c, i) => sum + c * (i || 1), 0) % 103);
  return codes.map(c => C128[c]).join('') + '2331112';
}

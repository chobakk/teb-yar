// SVG charts. They read right to left like the rest of the page: the first label is on the right, the value axis on the right edge.
import { state, fmt } from './format.js';
import { h, svg } from './dom.js';

// Fixed order, checked for colour-blind separation and 3:1 on white. Text never uses these.
const COLORS = ['#0f9d8c', '#2a66b5', '#b7791f', '#7a4fb0', '#c2475b'];
const formatOf = f => typeof f === 'function' ? f : fmt[f] ?? fmt.num;
function compact(v, format) {
  if (typeof format === 'function') return format(v);
  if (format === 'percent' || format === 'qty') return fmt[format](v);
  const n = format === 'money' && state.settings.currency !== 'rial' ? v / 10 : v, a = Math.abs(n);
  const [k, name] = a >= 1e9 ? [1e9, ' میلیارد'] : a >= 1e6 ? [1e6, ' میلیون'] : a >= 1e4 ? [1e3, ' هزار'] : [1, ''];
  return fmt.num(Math.round(n / k * 100) / 100) + name;
}
function ticks(min, max) {
  if (min === max) max = min + 1; // all zero
  const raw = (max - min || 1) / 4, k = 10 ** Math.floor(Math.log10(raw)), step = [1, 2, 2.5, 5, 10].find(m => m * k >= raw) * k;
  const out = [];
  for (let i = Math.floor(min / step); i <= Math.ceil(max / step); i++) out.push(i * step);
  return out;
}

function frame({ labels = [], series = [], format = 'num', height = 240, title }, draw, lines) {
  const show = formatOf(format), plot = h('div', { class: 'chart-plot', tabindex: 0 }), tip = h('div', { class: 'chart-tip', hidden: true, 'aria-hidden': 'true' });
  if (series.length > COLORS.length) console.warn('chart: at most 5 series; the rest is not drawn');
  series = series.slice(0, COLORS.length);
  const table = h('table', { class: 'sr-only' }, title && h('caption', title), h('tr', h('th'), series.map(s => h('th', s.name ?? ''))),
    labels.map((l, i) => h('tr', h('th', l), series.map(s => h('td', show(s.values[i]))))));
  const el = h('figure', { class: 'chart' },
    series.length > 1 && h('figcaption', { class: 'legend' }, series.map((s, i) => h('span', h('i', { class: lines ? 'line' : '', style: { background: COLORS[i] } }), s.name))),
    h('div', { class: 'chart-box' }, plot, tip), table);
  const values = series.flatMap(s => s.values).filter(v => typeof v === 'number');
  if (!labels.length || !values.length) { plot.replaceWith(h('div', { class: 'chart-empty', style: { height: `${height}px` } }, 'داده‌ای برای این بازه نیست.')); return el; }
  const scale = ticks(Math.min(0, ...values), Math.max(0, ...values)), lo = scale[0], hi = scale.at(-1);
  let at = -1, geometry;

  function render(width) {
    const names = scale.map(v => compact(v, format)), axis = Math.max(...names.map(n => n.length)) * 6.5 + 12, top = 10, bottom = 26;
    const w = width - axis, band = w / labels.length;
    const y = v => top + (hi - v) / (hi - lo) * (height - top - bottom), x = i => w - (i + 0.5) * band;
    const every = Math.ceil((Math.max(...labels.map(l => String(l).length)) * 7 + 8) / band);
    const cursor = svg('g');
    plot.replaceChildren(svg('svg', { width, height, 'aria-hidden': 'true' },
      scale.map((v, i) => [svg('line', { class: v === 0 ? 'axis' : 'grid', x1: 0, x2: w, y1: y(v), y2: y(v) }), svg('text', { x: width - 2, y: y(v) + 4, 'text-anchor': 'start' }, names[i])]),
      labels.map((l, i) => i % every === 0 && svg('text', { x: x(i), y: height - 8, 'text-anchor': 'middle' }, l)),
      draw({ x, y, band, series }), cursor));
    geometry = { x, y, band, cursor, w };
  }
  function point(i) {
    const { x, y, band, cursor, w } = geometry;
    at = i;
    cursor.replaceChildren(...(i < 0 ? [] : lines
      ? [svg('line', { class: 'cross', x1: x(i), x2: x(i), y1: 10, y2: height - 26 }), ...series.map((s, k) => typeof s.values[i] === 'number' && svg('circle', { cx: x(i), cy: y(s.values[i]), r: 5, fill: COLORS[k], class: 'ring' })).filter(Boolean)]
      : [svg('rect', { class: 'hover', x: x(i) - band / 2, width: band, y: 10, height: height - 36 })]));
    tip.hidden = i < 0;
    if (i < 0) return;
    tip.replaceChildren(h('strong', labels[i]), ...series.map((s, k) => h('div', h('i', { style: { background: COLORS[k] } }), s.name && h('span', s.name), h('b', show(s.values[i]) || '—'))));
    const half = tip.offsetWidth / 2, px = Math.max(half, Math.min(x(i), plot.clientWidth - half));
    tip.style.left = `${px - half}px`;
  }
  plot.addEventListener('pointermove', e => { const r = plot.getBoundingClientRect(), i = Math.floor((geometry.w - (e.clientX - r.left)) / geometry.band); point(i >= 0 && i < labels.length ? i : -1); });
  plot.addEventListener('pointerleave', () => point(-1));
  plot.addEventListener('blur', () => point(-1));
  plot.addEventListener('keydown', e => {
    const step = { ArrowLeft: 1, ArrowRight: -1 }[e.key];
    if (step) { e.preventDefault(); point(Math.max(0, Math.min(labels.length - 1, at + step))); }
  });
  plot.setAttribute('aria-label', `${title ?? 'نمودار'}؛ با کلیدهای چپ و راست مقدارها را ببینید`);
  plot.setAttribute('role', 'group');
  let width = 0;
  new ResizeObserver(([r]) => { const n = Math.floor(r.contentRect.width); if (n && n !== width) { width = n; render(n); point(-1); } }).observe(plot);
  plot.style.height = `${height}px`;
  return el;
}

/** o: {labels, series:[{name, values}], format:'money'|'qty'|'percent'|'num'|function, height, title (for screen readers)}. Up to 5 series. */
export const barChart = o => frame(o, ({ x, y, band, series }) => {
  const thick = Math.max(2, Math.min(24, band * 0.7 / series.length - 2)), all = series.length * (thick + 2) - 2;
  return series.map((s, k) => s.values.map((v, i) => {
    if (!v) return null;
    const right = x(i) + all / 2 - k * (thick + 2), left = right - thick, a = y(0), b = y(v), up = v > 0 ? 1 : -1, r = Math.min(4, thick / 2, Math.abs(a - b));
    return svg('path', { fill: COLORS[k], d: `M${left} ${a}V${b + up * r}Q${left} ${b} ${left + r} ${b}H${right - r}Q${right} ${b} ${right} ${b + up * r}V${a}z` });
  }));
}, false);

/** Same options as barChart. A null value leaves a gap. */
export const lineChart = o => frame(o, ({ x, y, series }) => series.map((s, k) => {
  let d = '', pen = false, last = -1;
  s.values.forEach((v, i) => { if (typeof v !== 'number') { pen = false; return; } d += `${pen ? 'L' : 'M'}${x(i)} ${y(v)}`; pen = true; last = i; });
  return [svg('path', { d, fill: 'none', stroke: COLORS[k], 'stroke-width': 2, 'stroke-linejoin': 'round', 'stroke-linecap': 'round' }),
    last >= 0 && svg('circle', { cx: x(last), cy: y(s.values[last]), r: 4, fill: COLORS[k], class: 'ring' })];
}), true);

/** items: [{label, value}] in the order to show; beyond five, the smallest are added up as «سایر». o: {format, size}. */
export function donut(items, { format = 'num', size = 168 } = {}) {
  const show = formatOf(format);
  items = items.filter(i => i.value > 0);
  if (items.length > 5) {
    const keep = [...items].sort((a, b) => b.value - a.value).slice(0, 4), rest = items.filter(i => !keep.includes(i));
    items = [...items.filter(i => keep.includes(i)), { label: 'سایر', value: rest.reduce((s, i) => s + i.value, 0) }];
  }
  const total = items.reduce((s, i) => s + i.value, 0);
  if (!total) return h('div', { class: 'chart-empty', style: { height: `${size}px` } }, 'داده‌ای برای این بازه نیست.');
  const r = size / 2 - 11, around = 2 * Math.PI * r, gap = items.length > 1 ? 2 : 0;
  let from = 0;
  const share = v => `${Math.round(v / total * 1000) / 10}٪`;
  return h('figure', { class: 'donut' },
    svg('svg', { width: size, height: size, viewBox: `0 0 ${size} ${size}`, 'aria-hidden': 'true' },
      items.map((i, k) => {
        const len = i.value / total * around, c = svg('circle', { cx: size / 2, cy: size / 2, r, fill: 'none', stroke: COLORS[k], 'stroke-width': 20, 'stroke-dasharray': `${Math.max(1, len - gap)} ${around}`, 'stroke-dashoffset': -from, transform: `rotate(-90 ${size / 2} ${size / 2})` }, svg('title', `${i.label}: ${show(i.value)} (${share(i.value)})`));
        from += len;
        return c;
      }),
      svg('text', { x: size / 2, y: size / 2 - 4, 'text-anchor': 'middle' }, 'جمع'), svg('text', { x: size / 2, y: size / 2 + 15, 'text-anchor': 'middle', class: 'strong' }, compact(total, format))),
    h('ul', items.map((i, k) => h('li', h('i', { style: { background: COLORS[k] } }), h('span', i.label), h('b', show(i.value)), h('small', share(i.value))))));
}

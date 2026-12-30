import { api, h, icon, fmt, go, button, pageHead, dateRange, select, card, statTile, barChart, lineChart, badge, emptyState, errorPanel, can, moneyUnit } from '../ui.js';

const STYLE = `
.dash-list li { display: flex; gap: 10px; align-items: center; padding-block: 7px; border-block-end: 1px solid var(--line); } .dash-list li:last-child { border: 0; } .dash-list a { color: inherit; text-decoration: none; } .dash-list a:hover { color: var(--primary); } .dash-list .grow { flex: 1; min-width: 0; overflow-wrap: anywhere; } .dash-list time { color: var(--ink-2); font-size: 12.5px; white-space: nowrap; }
.dash-list a.row { display: flex; gap: 10px; align-items: center; width: 100%; } .dash-list .badge { min-width: 34px; text-align: center; }
.first-steps { counter-reset: step; display: grid; gap: 10px; grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr)); } .first-steps a { display: grid; grid-template-columns: 30px 1fr; gap: 2px 10px; padding: 12px 14px; border: 1px solid var(--line-strong); border-radius: 8px; color: inherit; text-decoration: none; height: 100%; align-content: start; } .first-steps a:hover { background: var(--soft); border-color: var(--primary); }
.first-steps .mark { grid-row: 1 / 3; width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center; background: var(--primary-soft); color: var(--primary); font-weight: 700; } .first-steps .done .mark { background: var(--ok-soft); color: var(--ok); } .first-steps small { color: var(--ink-2); font-size: 12.5px; }
.dash-offer { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; justify-content: space-between; padding: 10px 14px; margin-block-end: 16px; border-radius: 8px; background: var(--primary-soft); } .dash-bands { display: flex; flex-wrap: wrap; gap: 0 16px; } .dash-band { flex: 1 1 100%; min-width: 0; margin-block-end: 16px; } .dash-bands .dash-band:first-child:not(:last-child) { flex: 1 1 170px; } .dash-bands .dash-band:last-child:not(:first-child) { flex: 3 1 510px; } .dash-bands .dash-band:last-child .stats { grid-template-columns: repeat(auto-fit, minmax(min(45%, 200px), 1fr)); } .dash-bands .stats { grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); } .dash-bands .dash-band:first-child .stat { background: var(--teal-night); color: #fff; } .dash-bands .dash-band:first-child a.stat:hover { background: var(--teal-deep); } .dash-bands .dash-band:first-child :is(.stat-label, .stat-sub) { color: #b9d5d6; } .dash-bands .dash-band:first-child .stat-value { color: var(--turquoise); font-size: 24px; } .dash-bands .dash-band:first-child .bad .stat-value { color: #ffb3a8; } .dash-bands .dash-band:first-child .warn .stat-value { color: #ffd27a; }
.dash-band h2 { font-size: 14px; margin-block-end: 6px; }
.chart-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-block: 0 10px; } .chart-head select { width: 130px; } .page [aria-busy=true] { opacity: .6; }`;

const tile = t => statTile({
  label: t.label, value: t.type === 'money' ? fmt.money(t.value) : fmt.num(t.value), tone: t.tone, link: t.link || null,
  sub: t.sub_label && (t.sub_label === 'فاکتور' ? `${fmt.num(t.sub ?? 0)} فاکتور` : `${t.sub_label} ${fmt.money(t.sub ?? 0)}`),
});
const band = (title, tiles) => tiles.length ? h('section', { class: 'dash-band' }, title && h('h2', title), h('div', { class: 'stats' }, tiles.map(tile))) : null;

const steps = s => card('برای شروع', h('p', { class: 'hint', style: { marginBlockEnd: '10px' } }, 'با این چند کار، برنامه آماده استفاده می‌شود.'),
  h('ol', { class: 'first-steps' }, s.steps.map((x, i) => h('li', h('a', { href: x.link, class: x.done ? 'done' : null }, h('span', { class: 'mark' }, x.done ? icon('check', 16) : fmt.num(i + 1)), h('strong', x.title, x.done && h('span', { class: 'sr-only' }, ' (انجام شد)')), h('small', x.hint))))));

export default {
  title: 'داشبورد',
  async render(el) {
    let preset = sessionStorage.getItem('dash.range') || 'month', by = sessionStorage.getItem('dash.by') || 'day', turn = 0;
    const range = dateRange({ value: preset === 'custom' ? 'month' : preset, onchange: () => { preset = range.preset; sessionStorage.setItem('dash.range', preset); load(); } });
    const body = h('div'), charts = h('div');
    const params = () => ({ from: range.value.from, to: range.value.to, all: preset === 'all' ? 1 : null });
    el.append(h('style', STYLE), pageHead('داشبورد', { sub: `${fmt.dateLong(new Date().toLocaleDateString('sv'))}، مبالغ به ${moneyUnit()}`, actions: [range, can('sales.create') && button('فروش جدید', { icon: 'cart', primary: true, onclick: () => go('#/pos') })].filter(Boolean) }), body);

    async function load() {
      const me = ++turn;
      body.setAttribute('aria-busy', 'true');
      try {
        const d = await api.get('/api/dashboard', params());
        if (me !== turn) return;
        draw(d);
      } catch (e) { if (me === turn) body.replaceChildren(errorPanel(e.message, load)); } finally { if (me === turn) body.removeAttribute('aria-busy'); }
    }
    function draw(d) {
      const of = g => d.tiles.filter(t => t.group === g), busy = !d.steps?.empty;
      const name = { today: 'امروز', week: 'این هفته', month: 'این ماه', year: 'امسال', all: 'از اول کار' }[preset] ?? `از ${fmt.date(d.from)} تا ${fmt.date(d.to)}`;
      range.hidden = !busy;
      body.replaceChildren(...[
        d.offer && h('div', { class: 'dash-offer' }, h('span', h('strong', `${d.offer.label} تمام شد. `), 'ببینید چقدر فروختید، چقدر هزینه شد و چقدر سود کردید.'), button(`گزارش ${d.offer.label}`, { primary: true, onclick: () => go(`#/month-report?year=${d.offer.year}&month=${d.offer.month}`) })),
        d.steps && steps(d.steps),
        busy && h('div', { class: 'dash-bands' }, preset !== 'today' && band('امروز', of('today')), band(name, of('period'))), busy && band('همین حالا', of('now')),
        busy && !d.steps && (can('sales.view') || can('reports.profit')) && charts,
        h('div', { class: 'cols' },
          busy && card('نیاز به رسیدگی', d.attention.length ? h('ul', { class: 'dash-list' }, d.attention.map(a => h('li', h('a', { class: 'row', href: a.link }, badge(fmt.num(a.count), a.tone), h('span', { class: 'grow' }, a.label), a.amount ? h('span', { class: 'n' }, fmt.money(a.amount)) : null)))) : h('p', { class: 'hint' }, 'کار عقب‌افتاده‌ای نیست.')),
          d.best && busy && !d.steps && card(`پرفروش‌ترین کالاها، ${name}`, d.best.length ? h('ul', { class: 'dash-list' }, d.best.map(b => h('li', h('a', { class: 'grow', href: b.link }, b.name), h('span', { class: 'n muted' }, `${fmt.qty(b.qty)} عدد`), h('span', { class: 'n' }, fmt.money(b.net))))) : h('p', { class: 'hint' }, 'در این بازه فروشی ثبت نشده است.')),
          d.activities && busy && card('آخرین کارها', d.activities.length ? h('ul', { class: 'dash-list' }, d.activities.map(a => h('li', h('span', { class: 'grow' }, a.summary, h('span', { class: 'muted' }, `، ${a.user}`)), h('time', fmt.dateTime(a.at))))) : h('p', { class: 'hint' }, 'هنوز کاری ثبت نشده است.'), h('p', h('a', { href: '#/activity' }, 'همه فعالیت‌ها')))),
      ].filter(Boolean));
      if (!d.tiles.length && !d.steps && !d.attention.length) body.replaceChildren(emptyState('برای دیدن خلاصه‌ها دسترسی بیشتری لازم است. از مدیر فروشگاه بخواهید.'));
    }

    async function drawCharts() {
      try {
        const s = await api.get('/api/dashboard/series', { by });
        const pick = select([{ value: 'day', label: 'روزانه' }, { value: 'week', label: 'هفتگی' }, { value: 'month', label: 'ماهانه' }, { value: 'year', label: 'سالانه' }], { value: by, 'aria-label': 'دوره نمودارها', onchange: e => { by = e.target.value; sessionStorage.setItem('dash.by', by); drawCharts().then(() => charts.querySelector('select')?.focus()); } });
        const many = s.labels.length > 20, labels = (...lists) => lists.flat().some(Boolean) ? s.labels : []; // only zeros: the chart says there is nothing
        charts.replaceChildren(h('div', { class: 'chart-head' }, h('h2', `نمودارها، ${s.title}`), pick), h('div', { class: 'cols', style: { '--min': '420px', marginBlockEnd: '16px' } },
          s.sales && card('فروش خالص', barChart({ labels: labels(s.sales), series: [{ name: 'فروش خالص', values: s.sales }], format: 'money', height: 220, title: 'نمودار فروش' })),
          s.income && card('درآمد و هزینه', (many ? lineChart : barChart)({ labels: labels(s.income, s.cost), series: [{ name: 'همه درآمدها', values: s.income }, { name: 'بهای کالا و هزینه‌ها', values: s.cost }], format: 'money', height: 220, title: 'نمودار درآمد و هزینه' }))));
      } catch (e) { charts.replaceChildren(errorPanel(e.message, drawCharts)); }
    }
    await load();
    drawCharts();
    const timer = setInterval(() => { if (!document.hidden) load(); }, 120000);
    return () => clearInterval(timer);
  },
};

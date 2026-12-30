// گزارش پایان ماه: one sentence, the calculation, then what stands behind it. Every figure opens the list it was added up from.
import { state, api, h, fmt, go, jalali, button, pageHead, select, card, statTile, barChart, donut, emptyState, moneyUnit, exportXLSX, can, lookup } from '../ui.js';
import { monthStory, cashStory, stepRows, monthSheetRows, printMonth } from '../print/reports.js';

const STYLE = `
.month-story { font-size: 19px; line-height: 2; font-weight: 500; max-width: 100ch; } .month-story b { font-weight: 700; white-space: nowrap; } .month-story b.good { color: var(--ok); } .month-story b.bad { color: var(--bad); }
.month-lead { padding: 16px 20px 18px; background: var(--paper); border-radius: 16px; margin-block-end: 16px; } .month-lead p + p { margin-block-start: 4px; }
.month-offer { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; justify-content: space-between; padding: 8px 12px 8px 8px; margin-block-end: 12px; border: 1px solid var(--line); border-radius: 8px; }
.steps td, .steps th { white-space: nowrap; } .steps td:nth-child(2) { white-space: normal; } .steps .op { width: 28px; text-align: center; color: var(--ink-2); padding-inline: 8px 0; } .steps .total td { font-weight: 700; background: var(--soft); } .steps .final td { font-size: 16px; border-block-start: 2px solid var(--teal); }
.steps a, .plain-links a { color: inherit; text-decoration: none; } .steps a:hover, .plain-links a:hover, .steps a:focus-visible, .plain-links a:focus-visible { color: var(--primary); text-decoration: underline; } .steps .side { color: var(--ink-2); font-weight: 400; }
.month-pick { display: flex; gap: 6px; align-items: center; } .month-pick select { width: auto; }
.month-more { margin-block-start: 10px; } .month-cash .stats { grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); }
@media (max-width: 560px) { .month-story { font-size: 16px; } .steps .side { display: none; } .month-pick { width: 100%; } .month-pick select { flex: 1; } }`;

const plain = (head, rows, empty) => rows.length ? h('div', { class: 'table-wrap' }, h('table', { class: 'data plain-links' }, h('thead', h('tr', head.map(([label, n]) => h('th', { scope: 'col', class: n ? 'n' : null }, label)))),
  h('tbody', rows.map(r => h('tr', r.map((c, i) => h('td', { class: head[i][1] ? 'n' : null }, c))))))) : h('p', { class: 'hint' }, empty);
const linked = (text, link) => link ? h('a', { href: link }, text) : text;

export default {
  title: 'گزارش پایان ماه',
  async render(el, { query }) {
    const m = await api.get('/api/reports/month', { year: query.year, month: query.month, branch_id: query.branch_id });
    const branches = state.user?.branch_id ? [] : await lookup('branches');
    const branch = query.branch_id ? `&branch_id=${query.branch_id}` : '', range = `from=${m.from}&to=${m.to}${branch}`;
    const open = (y, mo, b = branch) => go(`#/month-report?year=${y}&month=${mo}${b}`);
    const now = jalali.fromISO(jalali.today()), at = m.year * 12 + m.month - 1, last = now.jy * 12 + now.jm - 1;
    const step = n => open(Math.floor((at + n) / 12), (at + n) % 12 + 1);

    const month = select(Array.from({ length: 12 }, (_, i) => ({ value: i + 1, label: jalali.monthName(i + 1) })), { value: m.month, 'aria-label': 'ماه', onchange: e => pick(year.value, e.target.value) });
    const year = select(Array.from({ length: Math.max(6, now.jy - m.year + 1) }, (_, i) => ({ value: now.jy - i, label: String(now.jy - i) })), { value: m.year, 'aria-label': 'سال', onchange: e => pick(e.target.value, month.value) });
    const pick = (y, mo) => +y * 12 + +mo - 1 > last ? open(now.jy, now.jm) : open(y, mo); // a month that has not begun has no report
    const branchPick = branches.length > 1 && select([{ value: '', label: 'همه شعبه‌ها' }, ...branches.map(b => ({ value: b.id, label: b.name }))], { value: m.branch_id || '', 'aria-label': 'شعبه', onchange: e => open(m.year, m.month, e.target.value ? `&branch_id=${e.target.value}` : '') });

    el.append(h('style', STYLE), pageHead(`گزارش ${m.label}${m.branch ? `، ${m.branch}` : ''}`, {
      sub: m.running ? `این ماه هنوز تمام نشده است؛ حساب تا امروز، ${fmt.dateLong(m.to)}` : `از ${fmt.date(m.from)} تا ${fmt.date(m.to)}`,
      actions: [
        h('div', { class: 'month-pick' }, button('', { icon: 'chevron-right', title: 'ماه قبل', onclick: () => step(-1) }), month, year, button('', { icon: 'chevron-left', title: 'ماه بعد', disabled: at >= last, onclick: () => step(1) }), branchPick),
        can('export.use') && button('اکسل', { icon: 'excel', run: () => { const s = monthSheetRows(m); return exportXLSX(`گزارش ${m.label}`, s.columns, s.rows); } }),
        button('چاپ', { icon: 'print', primary: true, run: () => printMonth(m) }),
      ].filter(Boolean),
    }));
    if (m.offer) el.append(h('div', { class: 'month-offer' }, h('span', `${m.offer.label} تمام شده و گزارش آن آماده است.`), button(`دیدن گزارش ${m.offer.label}`, { onclick: () => open(m.offer.year, m.offer.month) })));

    const f = m.figures, to = `?to=${m.to}${branch}`;
    if (!f.sales && !f.spent && !f.income && !f.cost) {
      el.append(h('div', { class: 'month-lead' }, h('p', { class: 'month-story' }, monthStory(m))), emptyState('در این ماه نه فروشی ثبت شده و نه هزینه‌ای. ماه دیگری را انتخاب کنید.'), balances());
      return;
    }
    el.append(h('div', { class: 'month-lead' }, h('p', { class: 'month-story' }, monthStory(m)), h('p', { class: 'muted' }, compared())));

    const compareNote = m.running ? `ماه‌های دیگر هم فقط تا همین روز ماه حساب شده‌اند تا مقایسه درست باشد.` : null;
    el.append(h('section', { class: 'card' }, h('h2', 'سود چطور حساب شد؟'), h('p', { class: 'hint' }, `مبالغ به ${moneyUnit()}. روی هر عدد بزنید تا سندهای آن را ببینید. ${compareNote ?? ''}`),
      h('div', { class: 'table-wrap', style: { maxHeight: 'none', marginBlockStart: '8px' } }, h('table', { class: 'data steps' },
        h('thead', h('tr', h('th', { class: 'op' }, h('span', { class: 'sr-only' }, 'عمل')), h('th', { scope: 'col' }, 'شرح'), h('th', { scope: 'col', class: 'n' }, 'این ماه'), h('th', { scope: 'col', class: 'n side' }, 'درصد از فروش'), h('th', { scope: 'col', class: 'n side' }, m.previous.label), h('th', { scope: 'col', class: 'n side' }, m.last_year.label))),
        h('tbody', stepRows(m).map(s => {
          const link = `#/reports/entries?${s.account_id ? `account_id=${s.account_id}` : `section=${s.key}`}&${range}`;
          return h('tr', { class: s.total ? `total${s.key === 'profit' ? ' final' : ''}` : null }, h('td', { class: 'op' }, s.op), h('td', linked(s.label, link)), h('td', { class: `n ${s.value < 0 ? 'neg' : ''}` }, linked(fmt.money(s.value), link)),
            h('td', { class: 'n side' }, s.total && typeof s.rate === 'number' ? fmt.percent(s.rate) : ''), h('td', { class: 'n side' }, m.previous.empty ? '—' : fmt.money(s.previous)), h('td', { class: 'n side' }, m.last_year.empty ? '—' : fmt.money(s.last_year)));
        }))))));

    el.append(card('فروش و سود ناخالص هر روز', barChart({ labels: m.daily.sales.some(Boolean) ? m.daily.labels : [], series: [{ name: 'فروش خالص', values: m.daily.sales }, { name: 'سود ناخالص', values: m.daily.profit }], format: 'money', title: `فروش و سود روزانه ${m.label}` }), h('p', { class: 'hint' }, 'هزینه‌ها مثل اجاره و حقوق در سود روزانه نیامده‌اند.')));

    const spent = m.steps.filter(s => (s.key === 'expense' || s.key === 'loss') && s.amount < 0);
    el.append(h('div', { class: 'cols' },
      card('هزینه‌ها به تفکیک', spent.length ? donut(spent.map(s => ({ label: s.label, value: -s.amount })), { format: 'money' }) : h('p', { class: 'hint' }, 'در این ماه هزینه‌ای ثبت نشده است.'), h('p', { class: 'month-more' }, h('a', { href: `#/reports/expenses?${range}` }, 'گزارش کامل هزینه‌ها'))),
      cash()));

    const goods = m.products.filter(p => p.profit > 0);
    el.append(h('div', { class: 'cols' },
      card('سودآورترین کالاها', plain([['کالا'], ['تعداد', 1], ['فروش', 1], ['سود', 1]], goods.slice(0, 8).map(p => [linked(p.label, p.link), fmt.qty(p.qty), fmt.money(p.net), fmt.money(p.profit)]), 'در این ماه کالایی با سود فروخته نشده است.'), h('p', { class: 'month-more' }, h('a', { href: `#/reports/profit-product?${range}` }, 'سود همه کالاها'))),
      card('بهترین مشتریان', plain([['مشتری'], ['فاکتور', 1], ['خرید', 1], ['سود', 1]], m.customers.slice(0, 8).map(c => [linked(c.label, c.link), fmt.num(c.count), fmt.money(c.net), fmt.money(c.profit)]), 'در این ماه فروشی به نام مشتری ثبت نشده است.'), h('p', { class: 'month-more' }, h('a', { href: `#/reports/sales-customer?${range}` }, 'فروش به همه مشتریان')))));
    el.append(balances());

    function compared() {
      if (m.previous.empty) return `از ${m.previous.label} چیزی برای مقایسه ثبت نشده است.`;
      const p = m.steps.find(s => s.key === 'profit').previous, d = f.profit - p, when = m.running ? `همین روزهای ${m.previous.label}` : m.previous.label;
      if (f.profit < 0 || p < 0) return `در ${when} ${p < 0 ? 'زیان' : 'سود'} شما ${fmt.money(Math.abs(p), { unit: true })} بود.`;
      return d === 0 ? `سود شما با ${when} برابر است.` : `سود شما ${fmt.money(Math.abs(d), { unit: true })} ${d > 0 ? 'بیشتر' : 'کمتر'} از ${when} است.`;
    }
    function cash() {
      const c = m.cash;
      return card('پولی که واقعاً جابه‌جا شد', h('div', { class: 'month-cash' }, h('div', { class: 'stats' }, statTile({ label: 'پول دریافت‌شده', value: fmt.money(c.in), link: `#/reports/cash-docs?direction=in&${range}` }), statTile({ label: 'پول پرداخت‌شده', value: fmt.money(c.out), link: `#/reports/cash-docs?direction=out&${range}` }), statTile({ label: 'تغییر صندوق و بانک', value: fmt.money(c.change), tone: c.change < 0 ? 'bad' : '', link: `#/reports/cash-flow?${range}` }))),
        h('p', { style: { marginBlock: '10px' } }, cashStory(m)),
        plain([['عنوان'], ['دریافت', 1], ['پرداخت', 1]], c.items.map(i => [linked(i.label, `#/reports/cash-docs?flow=${i.flow}&${range}`), i.money_in ? fmt.money(i.money_in) : '', i.money_out ? fmt.money(i.money_out) : '']), 'در این ماه پولی دریافت یا پرداخت نشده است.'));
    }
    function balances() {
      const b = m.balances, tile = (label, value, link, sub) => statTile({ label, value: fmt.money(value), link, sub });
      return card(m.running ? 'وضعیت امروز' : `وضعیت در پایان ${m.label}`, h('div', { class: 'stats' },
        tile('موجودی کالا به بهای خرید', b.stock, can('products.cost') ? `#/reports/stock-value${to}` : null), tile('صندوق', b.cash, '#/funds'), tile('بانک', b.bank, '#/funds'), tile('طلب از مشتریان', b.customers_owe, `#/reports/debtors${to}&party_type=customer`), tile('بدهی به تأمین‌کنندگان', b.suppliers_owed, `#/reports/creditors${to}&party_type=supplier`),
        b.checks_in ? tile('چک‌های دریافتی وصول‌نشده', b.checks_in, '#/checks') : null, b.checks_out ? tile('چک‌های پرداختی پاس‌نشده', b.checks_out, '#/checks') : null,
        b.customers_credit ? tile('طلب مشتریان از شما', b.customers_credit, `#/reports/creditors${to}&party_type=customer`) : null, b.suppliers_owe ? tile('طلب شما از تأمین‌کنندگان', b.suppliers_owe, `#/reports/debtors${to}&party_type=supplier`) : null));
    }
  },
};

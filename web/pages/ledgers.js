// دفاتر: روزنامه، حساب (کل و معین)، تفصیلی.
import { h, state, api, go, fmt, can, badge, button, pageHead, dataTable, filterBar, picker, select, statTile, emptyState, plainTable, exportXLSX } from '../ui.js';
import { printStatement } from '../print/accounting.js';
import { KINDS, PARTY, accountPicker, branchField, sourceLink } from './journal.js';

const BOOKS = [['daily', 'دفتر روزنامه'], ['total', 'دفتر کل'], ['account', 'دفتر معین'], ['party', 'دفتر تفصیلی']];
const side = v => v ? `${fmt.money(Math.abs(v))} ${v > 0 ? 'بد' : 'بس'}` : '0'; // بدهکار، بستانکار

export default {
  title: 'دفاتر',
  async render(el, { query }) {
    const [accounts, branch] = await Promise.all([api.get('/api/accounts').then(r => r.rows), branchField(query.branch_id)]);
    const start = accounts.find(a => a.id === Number(query.account_id));
    const book = query.book === 'account' && start?.level < 3 ? 'total' : query.book ?? 'daily';
    const on = (...names) => v => names.includes(v.book);
    const named = query.book === 'party' && query.party_id ? (await api.get('/api/books/ledger', { party_type: query.party_type, party_id: query.party_id, limit: 1 })).party : null;
    const party = picker({ placeholder: 'نام…', search: async q => (await api.get('/api/books/parties', { type: filters.values().party_type, q })).map(p => ({ id: p.id, label: p.name })), value: named && { id: named.id, label: named.name } });
    const filters = filterBar([
      { name: 'book', label: 'دفتر', type: 'custom', input: select(BOOKS.map(([value, label]) => ({ value, label })), { value: book }) },
      { name: 'total_id', label: 'حساب کل یا گروه', type: 'custom', input: accountPicker(accounts.filter(a => a.level < 3), { value: query.account_id }), visible: on('total') },
      { name: 'leaf_id', label: 'حساب معین', type: 'custom', input: accountPicker(accounts.filter(a => a.level === 3), { value: query.account_id }), visible: on('account') },
      { name: 'party_type', label: 'نوع طرف حساب', type: 'custom', input: select(Object.entries(PARTY).map(([value, label]) => ({ value, label })), { value: query.party_type ?? 'customer' }), visible: on('party') },
      { name: 'party_id', label: 'طرف حساب', type: 'custom', input: party, visible: on('party') },
      { name: 'range', label: 'تاریخ', type: 'daterange', value: query.from || query.to ? { from: query.from ?? '', to: query.to ?? '' } : 'year' },
      branch,
    ].filter(Boolean), draw);
    filters.input('party_type').addEventListener('change', () => { party.value = null; });
    const out = h('div', { class: 'stack' });
    el.append(pageHead('دفاتر', { sub: 'روی هر ردیف بزنید تا سند آن باز شود.' }), filters, out);

    function draw() {
      const v = filters.values(), account_id = v.total_id ?? v.leaf_id;
      const params = { ...(account_id ? { account_id } : {}), ...(v.party_id ? { party_type: v.party_type, party_id: v.party_id } : {}), ...v.range, branch_id: v.branch_id ?? '' };
      // The address follows the filters, so going back from an entry shows the same book.
      history.replaceState(null, '', '#/ledgers?' + new URLSearchParams(Object.entries({ book: v.book, party_type: v.party_type, ...params }).filter(([, x]) => x)));
      if (v.book === 'daily') return out.replaceChildren(daily(params));
      if (v.book === 'party' ? !v.party_id : !account_id) return out.replaceChildren(emptyState(v.book === 'party' ? 'طرف حساب را انتخاب کنید تا گردش آن را ببینید.' : 'حساب را انتخاب کنید تا گردش آن را ببینید.'));
      out.replaceChildren(...ledger(v.book, params));
    }
    const open = r => go(`#/journal/${r.entry_id}`);
    const base = [
      { key: 'entry_date', label: 'تاریخ', type: 'date' },
      { key: 'number', label: 'سند', type: 'num', render: r => h('a', { href: `#/journal/${r.entry_id}` }, fmt.num(r.number)) },
    ];
    const text = { key: 'description', label: 'شرح', render: r => r.kind === 'reversal' ? [r.description, ' ', badge(...KINDS.reversal)] : r.description, exportValue: r => r.description };
    const amounts = ['debit', 'credit'].map((key, i) => ({ key, label: ['بدهکار', 'بستانکار'][i], type: 'money', sum: true, render: r => r[key] ? fmt.money(r[key]) : '' }));

    const daily = params => dataTable({ exportName: 'دفتر روزنامه', pageSize: 100, landscape: true, empty: 'در این بازه سندی ثبت نشده است.', onrow: open, load: p => api.get('/api/books/daily', { ...params, ...p }),
      columns: [...base, { key: 'code', label: 'کد' }, { key: 'account_name', label: 'حساب' }, { key: 'party_name', label: 'طرف حساب' }, text, ...amounts] });

    function ledger(kind, params) {
      const stats = h('div', { class: 'stats' }), book = BOOKS.find(b => b[0] === kind)[1], person = ['customer', 'supplier'].includes(params.party_type);
      const account = accounts.find(a => a.id === params.account_id);
      const name = () => `${book}، ${account ? `${account.code} ${account.name}` : `${PARTY[params.party_type]} ${party.item?.label ?? ''}`}`;
      const period = `از ${fmt.date(params.from) || 'ابتدا'} تا ${fmt.date(params.to) || 'امروز'}`;
      /** Whole book for paper and Excel, with its opening and closing lines. */
      async function whole() {
        let r, rows = [];
        do { r = await api.get('/api/books/ledger', { ...params, limit: 2000, offset: rows.length }); rows.push(...r.rows); } while (r.rows.length && rows.length < r.total);
        const line = x => [x.entry_date, x.number, kind === 'account' ? x.party_name : x.account_name, x.description, x.debit || null, x.credit || null, x.balance];
        return [[params.from || null, null, '', 'مانده اول', null, null, r.opening], ...rows.map(line), [params.to || null, null, '', 'جمع و مانده آخر', r.sums.debit, r.sums.credit, r.closing]];
      }
      const cols = [{ label: 'تاریخ', type: 'date' }, { label: 'سند', type: 'num' }, { label: kind === 'account' ? 'طرف حساب' : 'حساب' }, { label: 'شرح' }, { label: 'بدهکار', type: 'money' }, { label: 'بستانکار', type: 'money' }, { label: 'مانده', type: 'money' }];
      const table = dataTable({
        pageSize: 100, onrow: open, empty: 'در این بازه گردشی ثبت نشده است. مانده همان مانده اول است.',
        toolbar: [button('چاپ دفتر', { icon: 'print', run: async () => { const rows = await whole(), foot = rows.pop(); foot[0] = fmt.date(foot[0]); await printStatement({ branch: params.branch_id || state.user?.branch_id, title: name(), sub: period, body: plainTable(cols, rows, foot), note: 'مانده مثبت یعنی بدهکار و مانده منفی یعنی بستانکار.' }); } }),
          can('export.use') && button('فایل اکسل', { icon: 'excel', run: async () => exportXLSX(name(), cols, await whole()) })],
        load: async p => {
          const r = await api.get('/api/books/ledger', { ...params, ...p });
          stats.replaceChildren(statTile({ label: 'مانده اول', value: side(r.opening) }), statTile({ label: 'جمع بدهکار', value: fmt.money(r.sums.debit) }), statTile({ label: 'جمع بستانکار', value: fmt.money(r.sums.credit) }),
            statTile({ label: 'مانده آخر', value: side(r.closing), tone: 'info', sub: !r.closing ? 'بی‌حساب' : person ? (r.closing > 0 ? 'به فروشگاه بدهکار است' : 'از فروشگاه طلب دارد') : r.closing > 0 ? 'بدهکار' : 'بستانکار' }));
          return r;
        },
        columns: [...base, kind !== 'account' && { key: 'account_name', label: 'حساب', render: r => `${r.code} ${r.account_name}` }, kind !== 'party' && { key: 'party_name', label: 'طرف حساب' }, text, { key: 'source_type', label: 'منبع', render: sourceLink }, ...amounts,
          { key: 'balance', label: 'مانده', type: 'money', sortable: false, render: r => side(r.balance) }],
      });
      return [stats, table];
    }
    draw();
  },
};

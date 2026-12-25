// کدینگ حساب‌ها: the chart as a tree with balances.
import { h, api, fmt, can, norm, badge, button, pageHead, dataTable, filterBar, modal, form, confirmBox, toast, select, textInput, clearLookups } from '../ui.js';

const LEVELS = { 1: ['گروه', 'info'], 2: ['کل', 'ok'], 3: ['معین', 'muted'] };
const TYPES = [['asset', 'دارایی'], ['liability', 'بدهی'], ['equity', 'سرمایه'], ['revenue', 'درآمد'], ['expense', 'هزینه']].map(([value, label]) => ({ value, label }));
const typeName = t => TYPES.find(x => x.value === t)?.label;

export default {
  title: 'کدینگ حساب‌ها',
  async render(el) {
    const edit = can('accounting.edit');
    let all = [], closed = new Set();
    const children = id => all.filter(a => a.parent_id === id);
    const nextCode = p => {
      const taken = new Set(all.map(a => a.code)), wide = p.level === 2 ? 2 : 1;
      let n = Math.max(0, ...children(p.id).map(a => Number(a.code.slice(p.code.length)) || 0)) + 1;
      while (taken.has(p.code + String(n).padStart(wide, '0'))) n++;
      return p.code + String(n).padStart(wide, '0');
    };
    /** Rows in tree order. A search keeps every match with the accounts above it. */
    function visible() {
      const { q, idle } = filters.values(), words = norm(q).split(' ').filter(Boolean);
      const hit = a => words.every(w => a.code.startsWith(w) || norm(a.name).includes(w));
      const walk = parent => children(parent).flatMap(a => {
        if (!a.active && !idle) return [];
        const below = walk(a.id);
        if (words.length) return hit(a) || below.length ? [a, ...below] : [];
        return closed.has(a.id) ? [a] : [a, ...below];
      });
      return walk(null);
    }
    const draw = () => table.setRows(visible());
    async function load() { all = (await api.get('/api/accounts')).rows; draw(); }
    async function changed(text) { clearLookups('accounts'); toast(text); await load(); }

    function editor(account, parent) {
      const isNew = !account, locked = !isNew && (!!account.sys_key || children(account.id).length > 0);
      const parents = all.filter(a => isNew ? a.level < 3 && a.active : a.level === account.level - 1 && a.type === account.type);
      const code = textInput({ value: account?.code ?? (parent && nextCode(parent)), dir: 'ltr', inputmode: 'numeric', disabled: locked });
      const top = select(parents.map(a => ({ value: a.id, label: `${a.code} ${a.name}` })), { value: isNew ? parent?.id ?? null : account.parent_id, disabled: locked, placeholder: isNew || account.level === 1 ? 'ندارد (گروه جدید)' : undefined,
        onchange: () => { const p = all.find(a => a.id === top.value); if (p && !code.value.startsWith(p.code)) code.value = nextCode(p); } });
      const f = form([
        { name: 'parent_id', label: 'حساب بالادست', type: 'custom', input: top, span: 'full' },
        { name: 'type', label: 'نوع گروه', type: 'select', required: true, options: TYPES, value: account?.type, visible: v => isNew && !v.parent_id },
        { name: 'code', label: 'کد', type: 'custom', input: code, required: true, hint: locked ? null : 'با کد حساب بالادست شروع می‌شود.' },
        { name: 'name', label: 'نام', required: true, value: account?.name },
      ]);
      modal({ title: isNew ? 'حساب جدید' : `ویرایش ${account.name}`, width: 480,
        body: [f, locked && h('p', { class: 'hint' }, account.sys_key ? 'این حساب را خود برنامه به کار می‌برد؛ فقط نام آن عوض می‌شود.' : 'این حساب زیرمجموعه دارد؛ فقط نام آن عوض می‌شود.')],
        actions: [{ label: 'ذخیره', primary: true, run: async close => {
          if (!f.validate()) return;
          const v = f.values();
          if (isNew) await api.post('/api/accounts', { ...v, parent_id: v.parent_id ?? 0 });
          else await api.put(`/api/accounts/${account.id}`, locked ? { name: v.name } : v);
          close(); await changed('حساب ذخیره شد.');
        } }, { label: 'انصراف' }] });
      f.input('name').focus();
    }
    async function remove(a) {
      if (!await confirmBox(`حساب «${a.code} ${a.name}» حذف شود؟`, { danger: true, okLabel: 'حذف' })) return;
      await api.del(`/api/accounts/${a.id}`);
      await changed('حساب حذف شد.');
    }
    const setActive = async (a, active) => { await api.put(`/api/accounts/${a.id}`, { active }); await changed(active ? 'حساب فعال شد.' : 'حساب غیرفعال شد.'); };
    const toggle = a => { closed.has(a.id) ? closed.delete(a.id) : closed.add(a.id); draw(); };
    const fold = levels => { closed = new Set(all.filter(a => levels.includes(a.level)).map(a => a.id)); draw(); };

    const filters = filterBar([{ name: 'q', label: 'کد یا نام', placeholder: 'جستجو…' }, { name: 'idle', label: 'نمایش حساب‌های غیرفعال', type: 'checkbox' }], () => draw());
    const table = dataTable({
      exportName: 'کدینگ حساب‌ها', pageSize: 5000, empty: 'حسابی پیدا نشد.',
      toolbar: [button('فقط گروه‌ها', { ghost: true, onclick: () => fold([1]) }), button('تا سطح کل', { ghost: true, onclick: () => fold([2]) }), button('باز کردن همه', { ghost: true, onclick: () => fold([]) })],
      columns: [
        { key: 'name', label: 'حساب', sortable: false, exportValue: a => a.name, render: a => {
          const kids = a.level < 3 && children(a.id).length, open = !closed.has(a.id);
          return h('div', { style: { display: 'flex', alignItems: 'center', gap: '6px', paddingInlineStart: `${(a.level - 1) * 22}px`, fontWeight: a.level === 1 ? 700 : a.level === 2 ? 500 : 400 } },
            kids ? button('', { icon: open ? 'chevron-down' : 'chevron-left', ghost: true, title: open ? 'بستن زیرمجموعه' : 'باز کردن زیرمجموعه', 'aria-expanded': open, style: { minHeight: '28px', minWidth: '28px', padding: 0 }, onclick: () => toggle(a) }) : h('span', { style: { width: '28px' } }),
            h('a', { href: `#/ledgers?book=account&account_id=${a.id}` }, a.name), !a.active && badge('غیرفعال', 'warn'));
        } },
        { key: 'code', label: 'کد', sortable: false },
        { key: 'level', label: 'سطح', type: 'badge', tones: LEVELS, sortable: false },
        { key: 'type', label: 'نوع', sortable: false, render: a => typeName(a.type) },
        { key: 'debit', label: 'گردش بدهکار', type: 'money', sortable: false }, { key: 'credit', label: 'گردش بستانکار', type: 'money', sortable: false },
        { key: 'balance', label: 'مانده', type: 'money', sortable: false, exportValue: a => a.balance, render: a => a.balance ? [fmt.money(Math.abs(a.balance)), h('span', { class: 'hint' }, a.balance > 0 ? ' بد' : ' بس')] : '0' },
      ],
      actions: edit ? [
        { label: 'زیرحساب جدید', icon: 'plus', show: a => a.level < 3 && a.active, run: a => editor(null, a) },
        { label: 'ویرایش', icon: 'edit', run: a => editor(a) },
        { label: 'غیرفعال کردن', icon: 'ban', show: a => a.active && !a.sys_key && a.used, run: a => setActive(a, false) },
        { label: 'فعال کردن', icon: 'check', show: a => !a.active, run: a => setActive(a, true) },
        { label: 'حذف', icon: 'trash', danger: true, show: a => !a.sys_key && !a.used && !children(a.id).length, run: remove },
      ] : [],
    });
    el.append(pageHead('کدینگ حساب‌ها', { sub: 'حساب‌ها سه سطح دارند: گروه، کل و معین. سندها روی حساب معین ثبت می‌شوند.', actions: edit ? [button('حساب جدید', { icon: 'plus', primary: true, onclick: () => editor() })] : [] }), filters, table);
    await load();
  },
};

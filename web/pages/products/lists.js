// Categories, brands, units and price levels.
import { h, api, form, modal, dataTable, pageHead, tabs, button, confirmBox, toast, go, can, clearLookups } from '../../ui.js';
import { categoryTree } from './common.js';

const LISTS = {
  categories: { label: 'دسته‌ها', one: 'دسته', lookup: 'categories', empty: 'هنوز دسته‌ای نساخته‌اید. دسته‌بندی، پیدا کردن کالا و گزارش‌ها را ساده می‌کند.' },
  brands: { label: 'برندها', one: 'برند', lookup: 'brands', empty: 'هنوز برندی ثبت نشده است.' },
  units: { label: 'واحدها', one: 'واحد', lookup: 'units', empty: '' },
  'price-levels': { label: 'سطح‌های قیمت', one: 'سطح قیمت', lookup: 'price_levels', empty: '', hint: 'برای هر سطح، مثل عمده یا همکار، می‌توانید روی کالا قیمت جدا بگذارید و آن سطح را به گروه مشتری بدهید. سطح اول همان قیمت فروش عادی است.' },
};

export function renderLists(el, query) {
  const t = tabs(Object.entries(LISTS).map(([key, x]) => ({ key, label: x.label, render: () => list(key, x) })), { value: LISTS[query.tab] ? query.tab : 'categories', onchange: k => history.replaceState(null, '', `#/products/lists?tab=${k}`) });
  el.append(pageHead('دسته، برند، واحد و سطح قیمت', { actions: [button('بازگشت به کالاها', { onclick: () => go('#/products') })] }), t);
}

function list(key, x) {
  const path = `/api/${key}`, tree = key === 'categories';
  const load = async () => { const rows = await api.get(path); return tree ? categoryTree(rows) : rows; };
  const table = dataTable({
    exportName: x.label, load, empty: x.empty, pageSize: 200, toolbar: [button(`${x.one} جدید`, { primary: true, icon: 'plus', onclick: () => edit() })],
    onrow: r => edit(r),
    columns: [
      { key: 'name', label: 'نام', sortable: !tree, render: r => h('span', { style: { paddingInlineStart: `${(r.depth ?? 0) * 24}px` } }, r.depth ? '↲ ' : '', r.name) },
      { key: 'products', label: key === 'price-levels' ? 'کالای دارای قیمت جدا' : 'تعداد کالا', type: 'num', sortable: !tree },
    ],
    actions: [
      tree && { label: 'زیردستهٔ جدید', icon: 'plus', run: r => edit(null, r.id) },
      { label: 'ویرایش', icon: 'edit', run: r => edit(r) },
      can('products.delete') && { label: 'حذف', icon: 'trash', danger: true, run: async r => {
        if (!await confirmBox(`${x.one} «${r.name}» حذف شود؟`, { danger: true, okLabel: 'حذف' })) return;
        await api.del(`${path}/${r.id}`);
        done('حذف شد.');
      } },
    ].filter(Boolean),
  });
  const done = text => { clearLookups(x.lookup); toast(text); table.reload({ keepPage: true }); };
  function edit(r, parent) {
    const f = form([
      { name: 'name', label: `نام ${x.one}`, required: true, value: r?.name },
      tree && { name: 'parent_id', label: 'زیرمجموعهٔ', type: 'select', placeholder: 'هیچ‌کدام (دستهٔ اصلی)', value: r ? r.parent_id : parent, options: table.rows.filter(c => c.id !== r?.id).map(c => ({ value: c.id, label: c.path })) },
    ], { columns: 1 });
    modal({ title: r ? `ویرایش ${x.one}` : `${x.one} جدید`, width: 420, body: f, actions: [{ label: 'ذخیره', primary: true, run: async close => {
      if (!f.validate()) return;
      await (r ? api.put(`${path}/${r.id}`, f.values()) : api.post(path, f.values()));
      close(); done('ذخیره شد.');
    } }, { label: 'انصراف' }] });
  }
  return h('div', { class: 'stack' }, x.hint && h('p', { class: 'hint' }, x.hint), table);
}

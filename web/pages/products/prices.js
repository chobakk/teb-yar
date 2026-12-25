// Bulk price change: rule, live preview, apply.
import { h, api, form, dataTable, pageHead, card, button, confirmBox, toast, go, can, fmt, lookup, moneyUnit, errorPanel, state } from '../../ui.js';
import { categoryOptions } from './common.js';

export async function renderBulkPrice(el, query) {
  const levels = (await lookup('price_levels')).filter(l => l.id !== 1), cost = can('products.cost');
  const ids = query.ids ? query.ids.split(',').map(Number).filter(Boolean) : null;
  const kinds = [{ value: 'sale_price', label: 'قیمت فروش' }, cost && { value: 'purchase_price', label: 'قیمت خرید' }, ...levels.map(l => ({ value: `level:${l.id}`, label: `قیمت ${l.name}` }))].filter(Boolean);
  const unit = state.settings.currency === 'rial' ? 1 : 10;
  const f = form([
    { name: 'field', label: 'کدام قیمت عوض شود؟', type: 'select', required: true, options: kinds },
    { name: 'from', label: 'بر پایهٔ', type: 'select', required: true, options: [{ value: '', label: 'همان قیمت فعلی' }, ...kinds] },
    { name: 'way', label: 'تغییر', type: 'select', required: true, options: [{ value: 1, label: 'افزایش' }, { value: -1, label: 'کاهش' }] },
    { name: 'mode', label: 'روش', type: 'select', required: true, options: [{ value: 'percent', label: 'درصد' }, { value: 'amount', label: 'مبلغ ثابت' }] },
    { name: 'percent', label: 'چند درصد؟', type: 'percent', visible: v => v.mode === 'percent' },
    { name: 'amount', label: 'چه مبلغی؟', type: 'money', visible: v => v.mode === 'amount' },
    { name: 'round', label: 'رند کردن', type: 'select', required: true, value: 1000 * unit, options: [{ value: 0, label: 'رند نشود' }, ...[100, 500, 1000, 5000, 10000, 50000].map(n => ({ value: n * unit, label: `به ${fmt.num(n)} ${moneyUnit()}` }))] },
    !ids && { name: 'category_id', label: 'فقط دستهٔ', type: 'select', options: categoryOptions(), placeholder: 'همهٔ دسته‌ها' },
    !ids && { name: 'brand_id', label: 'فقط برند', type: 'select', options: lookup('brands'), placeholder: 'همهٔ برندها' },
    { name: 'reason', label: 'دلیل', placeholder: 'مثلاً گرانی تیر ماه', hint: 'در تاریخچهٔ قیمت هر کالا می‌ماند' },
  ], { columns: 4 });

  const body = () => { const v = f.values(); return { field: v.field, from: v.from, mode: v.mode, value: (v.way ?? 1) * ((v.mode === 'percent' ? v.percent : v.amount) ?? 0), round: v.round, category_id: v.category_id ?? 0, brand_id: v.brand_id ?? 0, reason: v.reason, ...(ids ? { ids } : {}) }; };
  const note = h('p', { class: 'hint', role: 'status' }), result = h('div');
  const table = dataTable({ title: 'پیش‌نمایش', rows: [], empty: 'با این انتخاب قیمتی عوض نمی‌شود. درصد یا مبلغ را وارد کنید.', columns: [
    { key: 'code', label: 'کد', render: r => h('span', { class: 'ltr' }, r.code) }, { key: 'name', label: 'نام کالا' }, { key: 'old_price', label: 'قیمت فعلی', type: 'money' }, { key: 'new_price', label: 'قیمت تازه', type: 'money' }, { key: 'diff', label: 'تفاوت', type: 'money' }] });
  const apply = button('اعمال قیمت‌های تازه', { primary: true, icon: 'check', disabled: true, run: async () => {
    const n = table.rows.length;
    if (!await confirmBox(`قیمت ${fmt.num(n)} کالا عوض می‌شود. قیمت‌های قبلی در تاریخچهٔ هر کالا می‌ماند.`, { okLabel: 'اعمال شود' })) return;
    const r = await api.post('/api/products/bulk-price', body());
    toast(`قیمت ${fmt.num(r.changed)} کالا عوض شد.`);
    go('#/products');
  } });
  let seq = 0, timer;
  async function preview() {
    const me = ++seq, b = body();
    apply.disabled = true;
    if (!b.value && !b.from) { table.setRows([]); note.textContent = ''; result.replaceChildren(table); return; }
    try {
      const r = await api.post('/api/products/bulk-price/preview', b);
      if (me !== seq) return;
      table.setRows(r.rows.map(x => ({ ...x, diff: x.new_price - x.old_price })));
      note.textContent = r.skipped ? `${fmt.num(r.skipped)} کالا قیمت پایه ندارد و کنار گذاشته شد.` : '';
      apply.disabled = !r.rows.length;
      result.replaceChildren(table);
    } catch (e) { if (me === seq) result.replaceChildren(errorPanel(e.message)); }
  }
  f.addEventListener('input', () => { apply.disabled = true; clearTimeout(timer); timer = setTimeout(preview, 300); });
  f.addEventListener('change', () => { clearTimeout(timer); timer = setTimeout(preview, 50); });
  result.append(table);
  el.append(pageHead('تغییر گروهی قیمت', { sub: ids ? `برای ${fmt.num(ids.length)} کالای انتخاب‌شده` : 'اول نتیجه را ببینید، بعد اعمال کنید.', actions: [apply, button('بازگشت', { onclick: () => go('#/products') })] }), card(null, f), note, result);
  preview();
  return () => { seq++; clearTimeout(timer); };
}

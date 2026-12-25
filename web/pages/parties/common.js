// What the pages of customers and suppliers share: names, the record form, debit/credit notes, sharing the balance.
import { h, api, state, can, fmt, jalali, form, modal, menu, toast, badge, icon, confirmBox, lookup, clearLookups, newRequestId } from '../../ui.js';

export const KINDS = {
  customer: { key: 'customer', page: 'customers', one: 'مشتری', many: 'مشتریان', docs: '#/sales/', returns: '#/sales-returns/', edit: 'customers.edit' },
  supplier: { key: 'supplier', page: 'suppliers', one: 'تأمین‌کننده', many: 'تأمین‌کنندگان', docs: '#/purchases/', returns: '#/purchase-returns/', edit: 'suppliers.edit' },
};
export const link = (k, id) => `#/${k.page}/${id}`;

/** The sales page reads ?customer=, the plan for all modules says ?customer_id=. */
export const posLink = id => `#/pos?customer=${id}&customer_id=${id}`;

/** On a narrow screen the chosen tab may be outside the visible part of the tab row. */
export const showTab = view => view.querySelector('[role=tab][aria-selected=true]').scrollIntoView({ block: 'nearest', inline: 'nearest' });

/** 'بدهکار' = the party owes the shop. */
export const side = balance => balance > 0 ? 'بدهکار' : balance < 0 ? 'بستانکار' : 'تسویه';
export const sideBadge = balance => badge(side(balance), balance > 0 ? 'warn' : balance < 0 ? 'info' : 'ok');
export const abs = balance => fmt.money(Math.abs(balance ?? 0));

const sides = [{ value: 'debtor', label: 'بدهکار (باید به فروشگاه بدهد)' }, { value: 'creditor', label: 'بستانکار (از فروشگاه طلب دارد)' }];
const signedAmount = (amount, who) => (who === 'creditor' ? -1 : 1) * (amount ?? 0);

/** Form for a new or existing record. onsaved(row) runs after saving. */
export async function editParty(k, row, onsaved) {
  const isCustomer = k.key === 'customer', old = row ?? {}, requestId = newRequestId();
  const [groups, levels] = isCustomer ? await Promise.all([lookup('customer_groups'), lookup('price_levels')]) : [];
  const showOpening = !row && can('parties.adjust');
  const f = form([
    { name: 'name', label: 'نام', required: true, value: old.name, span: 2, maxlength: 200, placeholder: isCustomer ? 'شخص، درمانگاه یا شرکت' : 'شرکت یا شخص فروشنده' },
    { name: 'code', label: 'کد', value: old.code, dir: 'ltr', placeholder: 'خودکار', class: 'number' },
    { name: 'phone', label: 'تلفن همراه', value: old.phone, dir: 'ltr', class: 'number' },
    { name: 'phone2', label: 'تلفن دوم', value: old.phone2, dir: 'ltr', class: 'number' },
    isCustomer ? { name: 'group_id', label: 'گروه', type: 'select', options: groups, value: old.group_id ?? null } : { name: 'contact_name', label: 'نام رابط', value: old.contact_name },
    { name: 'national_id', label: 'کد ملی / شناسه ملی', value: old.national_id, dir: 'ltr', inputmode: 'numeric', class: 'number' },
    { name: 'economic_code', label: 'کد اقتصادی', value: old.economic_code, dir: 'ltr', inputmode: 'numeric', class: 'number' },
    isCustomer && { name: 'birth_date', label: 'تاریخ تولد', type: 'date', value: old.birth_date },
    isCustomer && { name: 'credit_limit', label: 'سقف اعتبار', type: 'money', value: old.credit_limit || null, hint: 'خالی یعنی بدون سقف' },
    isCustomer && { name: 'discount_rate', label: 'تخفیف ویژه', type: 'percent', value: old.discount_rate || null, hint: 'خالی یعنی تخفیف گروه' },
    isCustomer && { name: 'price_level_id', label: 'سطح قیمت', type: 'select', options: levels, value: old.price_level_id ?? null, placeholder: 'مثل گروه' },
    !isCustomer && { name: 'payment_days', label: 'مهلت پرداخت (روز)', type: 'number', value: old.payment_days || null },
    !isCustomer && { name: 'bank_info', label: 'شماره کارت یا شبا', value: old.bank_info, span: 'full', dir: 'ltr', class: 'number' },
    { name: 'address', label: 'نشانی', value: old.address, span: 'full' },
    { name: 'info', label: 'توضیحات', type: 'textarea', rows: 2, value: old.info, span: 'full' },
    isCustomer && { name: 'is_vip', label: 'مشتری ویژه (VIP)', type: 'checkbox', value: !!old.is_vip, span: 'full' },
    showOpening && { name: 'opening_amount', label: 'مانده اول', type: 'money', hint: 'اگر از قبل با هم حساب دارید' },
    showOpening && { name: 'opening_side', label: 'نوع مانده', type: 'select', required: true, options: sides, value: isCustomer ? 'debtor' : 'creditor', visible: v => v.opening_amount },
    showOpening && { name: 'opening_date', label: 'تاریخ مانده', type: 'date', required: true, value: jalali.today(), visible: v => v.opening_amount },
  ], { columns: 3 });

  if (isCustomer) f.input('is_vip').closest('.field').style.marginBlockStart = 0; // it stands on its own row

  // Doubtful values are shown while the form is being filled; they never stop saving.
  const notes = h('div', { role: 'status' });
  let turn = 0, shown = [];
  const show = list => { shown = list; notes.replaceChildren(...list.map(t => h('p', { class: 'badge warn', style: { whiteSpace: 'normal', display: 'block', marginBlockEnd: '4px' } }, icon('alert', 14), ' ', t))); };
  f.addEventListener('change', async e => {
    if (!['name', 'phone', 'phone2', 'national_id'].some(n => f.input(n)?.contains(e.target))) return;
    const v = f.values(), me = ++turn;
    const r = await api.get(`/api/${k.page}/check`, { name: v.name, phone: v.phone, phone2: v.phone2, national_id: v.national_id, id: old.id }).catch(() => null);
    if (r && me === turn) show(r.warnings);
  });

  modal({
    title: row ? `ویرایش ${old.name}` : `${k.one} جدید`, width: 820, body: [f, notes],
    actions: [{ label: 'ذخیره', primary: true, run: async close => {
      if (!f.validate()) return;
      const { opening_amount: amount, opening_side: who, ...v } = f.values();
      if (amount) v.opening = signedAmount(amount, who);
      const saved = row ? await api.put(`/api/${k.page}/${row.id}`, { ...v, updated_at: row.updated_at }, { requestId }) : await api.post(`/api/${k.page}`, v, { requestId });
      close();
      if (k.key === 'supplier') clearLookups('suppliers');
      toast(`«${saved.name}» ذخیره شد.`);
      for (const w of saved.warnings.filter(w => !shown.includes(w))) toast(w, 'info');
      onsaved(saved);
    } }, { label: 'انصراف' }],
  });
}

// Accounts that only their own documents may change; the server refuses them too.
const ENGINE = ['cash', 'bank', 'inventory', 'ar', 'ap', 'customer_deposit', 'supplier_deposit', 'notes_rec', 'notes_collect', 'notes_pay'];
const KIND_TITLES = { opening: 'مانده اول', debit: 'سند بدهکار', credit: 'سند بستانکار' };
export const adjustmentTitle = kind => KIND_TITLES[kind] ?? kind;

/** Opening balance, debit note or credit note. doc: a saved one to edit. */
export async function editAdjustment(k, party, { kind = 'debit', doc } = {}, onsaved) {
  kind = doc?.kind ?? kind;
  const opening = kind === 'opening', requestId = newRequestId();
  const accounts = opening ? [] : (await lookup('accounts')).filter(a => a.level === 3 && !ENGINE.includes(a.sys_key)).map(a => ({ value: a.id, label: `${a.name} (${a.code})`, key: a.sys_key }));
  const usual = way => accounts.find(a => a.key === (way === 'debit' ? 'other_income' : 'exp_misc'))?.value;
  const f = form([
    !opening && !doc && { name: 'kind', label: 'نوع سند', type: 'select', required: true, value: kind, options: [{ value: 'debit', label: `بدهکار: بدهی ${k.one} به فروشگاه بیشتر شود` }, { value: 'credit', label: `بستانکار: بدهی ${k.one} کمتر یا طلبش بیشتر شود` }], span: 'full' },
    { name: 'amount', label: 'مبلغ', type: 'money', required: true, value: doc ? Math.abs(doc.amount) : null, validate: v => v > 0 ? null : 'مبلغ باید بیشتر از صفر باشد.' },
    { name: 'doc_date', label: 'تاریخ', type: 'date', required: true, value: doc?.doc_date ?? jalali.today() },
    opening && { name: 'side', label: 'نوع مانده', type: 'select', required: true, options: sides, value: doc ? (doc.amount < 0 ? 'creditor' : 'debtor') : k.key === 'customer' ? 'debtor' : 'creditor', span: 'full' },
    !opening && { name: 'account_id', label: 'حساب مقابل', type: 'select', required: true, options: accounts, value: doc?.account_id ?? usual(kind), span: 'full', hint: 'اگر مطمئن نیستید، تغییرش ندهید.' },
    { name: 'note', label: 'شرح', value: doc?.note, span: 'full', placeholder: opening ? '' : 'مثلاً کرایه، اشتباه حساب، تخفیف توافقی' },
    doc && { name: 'reason', label: 'دلیل ویرایش', span: 'full' },
  ]);
  f.input('kind')?.addEventListener('change', e => f.set({ account_id: usual(e.target.value) }));
  modal({
    title: `${doc ? 'ویرایش ' : ''}${opening || doc ? KIND_TITLES[kind] : 'سند بدهکار/بستانکار'} ${party.name}`, width: 520, body: f,
    actions: [{ label: 'ذخیره', primary: true, run: async close => {
      if (!f.validate()) return;
      const { side: who, ...v } = f.values();
      v.kind ??= kind;
      if (opening) v.amount = signedAmount(v.amount, who);
      if (doc) await api.put(`/api/party-adjustments/${doc.id}`, { ...v, version: doc.version }, { requestId });
      else await api.post('/api/party-adjustments', { ...v, party_type: k.key, party_id: party.id }, { requestId });
      close(); toast('سند ذخیره شد.'); onsaved();
    } }, { label: 'انصراف' }],
  });
}
export async function voidAdjustment(doc, onsaved) {
  const ok = await confirmBox(`${adjustmentTitle(doc.kind)} شماره ${doc.number} به مبلغ ${fmt.money(Math.abs(doc.amount), { unit: true })} باطل شود؟`, { danger: true, reason: true, okLabel: 'ابطال' });
  if (!ok) return;
  await api.post(`/api/party-adjustments/${doc.id}/void`, ok);
  toast('سند باطل شد.'); onsaved();
}

/** Deactivate or activate; an open balance is mentioned first. */
export async function toggleActive(k, row, onsaved) {
  if (row.active && !await confirmBox(`«${row.name}» غیرفعال شود؟ دیگر در فاکتور جدید دیده نمی‌شود، ولی سندهایش می‌ماند.${row.balance ? `\nهنوز ${fmt.money(Math.abs(row.balance), { unit: true })} ${side(row.balance)} است.` : ''}`, { okLabel: 'غیرفعال شود' })) return;
  await api.put(`/api/${k.page}/${row.id}`, { active: !row.active });
  if (k.key === 'supplier') clearLookups('suppliers');
  toast(row.active ? 'غیرفعال شد.' : 'فعال شد.'); onsaved();
}
export async function removeParty(k, row, onsaved) {
  if (!await confirmBox(`«${row.name}» برای همیشه حذف شود؟`, { danger: true, okLabel: 'حذف' })) return;
  await api.del(`/api/${k.page}/${row.id}`);
  if (k.key === 'supplier') clearLookups('suppliers');
  toast('حذف شد.'); onsaved();
}

/** Short text about the balance, ready to send. */
export function balanceText(party) {
  const shop = state.settings.shop_name || 'طب یار', amount = fmt.money(Math.abs(party.balance), { unit: true }).replaceAll('\u200e', '');
  const start = `${party.name}، سلام.\nحساب شما با ${shop} تا تاریخ ${fmt.date(jalali.today())}`;
  return [party.balance === 0 ? `${start} تسویه است.` : `${start}، ${amount} ${side(party.balance)} است.`,
    state.settings.shop_phone && `تلفن فروشگاه: ${state.settings.shop_phone}`].filter(Boolean).join('\n');
}
export function shareMenu(anchor, party) {
  const text = balanceText(party), mobile = [party.phone, party.phone2].find(p => /^09\d{9}$/.test(p ?? '')) ?? '';
  const open = href => { const a = h('a', { href, target: '_blank', rel: 'noopener' }); document.body.append(a); a.click(); a.remove(); };
  menu(anchor, [
    { label: 'فرستادن در واتساپ', icon: 'phone', run: () => open(`https://wa.me/${mobile && '98' + mobile.slice(1)}?text=${encodeURIComponent(text)}`) },
    { label: 'فرستادن با پیامک', icon: 'phone', run: () => open(`sms:${mobile}?body=${encodeURIComponent(text)}`) },
    { label: 'کپی متن', icon: 'copy', run: async () => { await navigator.clipboard.writeText(text); toast('متن مانده حساب کپی شد.'); } },
  ]);
}

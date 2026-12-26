// Shared by the sales pages: labels, the discount box and sending an invoice to the customer.
import { h, fmt, state, api, button, menu, moneyInput, percentInput, moneyUnit, toast, latin, letterhead } from '../../ui.js';

export const SALE_STATUS = { posted: ['ثبت‌شده', 'ok'], draft: ['پیش‌فاکتور', 'info'], void: ['باطل', 'bad'] };
/** Payment state of a posted invoice as [label, tone]. */
export const payState = s => s.status !== 'posted' ? SALE_STATUS[s.status] : s.remaining === 0 ? ['تسویه‌شده', 'ok'] : s.remaining === s.total ? ['پرداخت‌نشده', 'bad'] : ['مانده دارد', 'warn'];
export const balanceText = b => !b ? 'بی‌حساب' : `${fmt.money(Math.abs(b), { unit: true })} ${b > 0 ? 'بدهکار' : 'بستانکار'}`;
export const PAPERS = [['a4', 'A4'], ['a5', 'A5'], ['thermal80', 'فیش 80 میلی‌متر'], ['thermal58', 'فیش 58 میلی‌متر']];

/** A box that takes a percentage or an amount; the button beside it switches. .set({rate, amount}); onchange({rate, amount}) with one of them null. */
export function discountInput({ rate = null, amount = 0, disabled, label = 'تخفیف', onchange }) {
  let byRate = rate !== null || !amount;
  const money = moneyInput({ disabled, 'aria-label': `${label} به ${moneyUnit()}` }), percent = percentInput({ disabled, 'aria-label': `${label} به درصد` });
  delete percent.dataset.unit; // the switch already shows the unit
  const unit = h('button', { type: 'button', class: 'unit-switch', disabled, title: 'تغییر بین درصد و مبلغ', tabindex: -1, onclick: () => { byRate = !byRate; paint(); (byRate ? percent : money).focus(); } });
  const el = h('div', { class: 'discount' }, percent, money, unit);
  const paint = () => { percent.hidden = !byRate; money.hidden = byRate; unit.textContent = byRate ? '٪' : moneyUnit(); };
  percent.addEventListener('change', () => onchange?.({ rate: percent.value ?? 0, amount: null }));
  money.addEventListener('change', () => onchange?.({ rate: null, amount: money.value ?? 0 }));
  el.set = v => {
    if (el.contains(document.activeElement)) return; // never under the user's hands
    byRate = v.rate !== null && v.rate !== undefined || !v.amount && byRate;
    percent.value = v.rate || null; money.value = v.amount || null;
    paint();
  };
  el.control = percent;
  el.set({ rate, amount });
  return el;
}

/** Invoice as a few lines of text for a message. shop: from letterhead(). */
export function saleText(s, shop) {
  const money = n => fmt.money(n, { unit: true });
  return [
    shop.name, `${s.status === 'draft' ? 'پیش‌فاکتور' : 'فاکتور فروش'} ${s.number} - ${fmt.date(s.doc_date)}`, s.customer_name && `خریدار: ${s.customer_name}`, '',
    ...s.items.map(i => `${i.product_name} - ${fmt.qty(i.unit_qty)} ${i.unit_name} × ${fmt.money(i.price)} = ${fmt.money(i.gross - i.discount)}`), '',
    s.invoice_discount > 0 && `تخفیف: ${money(s.invoice_discount)}`, s.tax > 0 && `مالیات: ${money(s.tax)}`, s.extra > 0 && `حمل و خدمات: ${money(s.extra)}`, s.installment_fee > 0 && `کارمزد اقساط: ${money(s.installment_fee)}`,
    `مبلغ کل: ${money(s.total)}`, s.status === 'posted' && s.remaining > 0 && `مانده: ${money(s.remaining)}`,
    ...(s.installments ?? []).filter(i => i.status !== 'void').map(i => `قسط ${i.seq}: ${fmt.date(i.due_date)} - ${money(i.amount - i.paid)}`),
    shop.phone && `تلفن: ${shop.phone}`,
  ].filter(x => x !== false && x !== null && x !== undefined && x !== '').join('\n');
}

/** 09121234567 or +98… → 989121234567; '' when it is no mobile number. */
export function mobile(phone) {
  const d = latin(phone).replace(/\D/g, '').replace(/^00/, '').replace(/^98/, '').replace(/^0/, '');
  return /^9\d{9}$/.test(d) ? `98${d}` : '';
}
const openLink = href => { const a = h('a', { href, target: '_blank', rel: 'noopener' }); document.body.append(a); a.click(); a.remove(); };

/** Button with the ways to send an invoice. The text is copied first, so it can be pasted when no program opens. */
export function shareButton(sale) {
  const copy = async text => {
    try { await navigator.clipboard.writeText(text); } catch { // no clipboard permission: the old way
      const t = h('textarea', { value: text, style: { position: 'fixed', opacity: 0 } });
      document.body.append(t); t.select(); document.execCommand('copy'); t.remove();
    }
  };
  const btn = button('ارسال برای مشتری', { icon: 'phone', 'aria-haspopup': 'menu', run: async () => {
    const s = typeof sale === 'function' ? sale() : sale, text = saleText(s, await letterhead(s.branch_id)), to = mobile(s.customer_phone);
    menu(btn, [
      { label: 'کپی متن فاکتور', icon: 'copy', run: async () => { await copy(text); toast('متن فاکتور کپی شد.'); } },
      { label: to ? 'واتساپ' : 'واتساپ (انتخاب مخاطب)', icon: 'phone', run: async () => { await copy(text); openLink(`https://wa.me/${to}?text=${encodeURIComponent(text)}`); } },
      { label: 'پیامک', icon: 'phone', run: async () => { await copy(text); openLink(`sms:${to && `+${to}`}?body=${encodeURIComponent(text)}`); toast('متن فاکتور کپی هم شد.', 'info'); } },
    ]);
  } });
  return btn;
}
export const printMenu = (label, print, o = {}) => {
  const btn = button(label, { icon: 'print', ...o, 'aria-haspopup': 'menu', onclick: () => menu(btn, PAPERS.map(([paper, name]) => ({ label: `${name}${state.settings.print_paper === paper ? ' (پیش‌فرض)' : ''}`, icon: 'print', run: () => print(paper) }))) });
  return btn;
};
export const loadSale = id => api.get(`/api/sales/${id}`);

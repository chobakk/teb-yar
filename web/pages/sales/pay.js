// Payment dialog of the sale screen.
import { h, fmt, can, modal, button, field, select, moneyInput, textInput, dateInput, numberInput, checkbox, lookup, paymentEditor, enterNext, jalali, busy } from '../../ui.js';
import { discountInput } from './common.js';

const MODES = [['cash', 'نقد'], ['card', 'کارت‌خوان'], ['transfer', 'انتقال بانکی'], ['check', 'چک'], ['mixed', 'ترکیبی'], ['credit', 'نسیه'], ['installment', 'قسطی']];

/** The way an invoice that is being edited was paid before. */
function startMode(cart) {
  const pays = cart.payments ?? [];
  if (cart.installment) return 'installment';
  if (cart.id && cart.status === 'posted' && !pays.length) return cart.credit_kept || cart.remaining > 0 ? 'credit' : 'cash';
  if (pays.length === 1 && cart.remaining === 0 && ['cash', 'card', 'transfer'].includes(pays[0].method)) return pays[0].method;
  return pays.length ? 'mixed' : 'cash';
}

/** o.quote(pay) asks the server for the totals; o.save(pay, {print, change}) stores the invoice and returns true when it is done. */
export async function openPay({ cart, quote, save }) {
  const [cashboxes, banks, first] = await Promise.all([lookup('cashboxes'), lookup('banks'), quote({ payments: [] })]);
  const named = !!cart.customer, credit = named && can('sales.credit'), old = cart.payments ?? [];
  let q = first, mode = startMode(cart), view, closed = false, turn = 0;
  if (mode === 'credit' && !credit) mode = 'cash';
  const useCredit = first.customer && (first.customer.credit_available > 0 || cart.credit_kept)
    ? checkbox(`استفاده از بستانکاری و بیعانه مشتری (${fmt.money(first.customer.credit_available, { unit: true })})`, { value: cart.use_credit ?? !!cart.credit_kept, onchange: refresh }) : null;
  const asked = pay => ({ ...pay, use_credit: useCredit ? useCredit.checked : null });
  const due = () => q.total - q.credit_used;

  const total = h('strong', { class: 'pay-total' }), covered = h('p', { class: 'hint' }), body = h('div', { class: 'pay-view' }), problem = h('p', { class: 'form-error', role: 'alert', hidden: true });
  const say = text => { problem.textContent = text ?? ''; problem.hidden = !text; };
  const radios = h('div', { class: 'pay-modes', role: 'radiogroup', 'aria-label': 'روش پرداخت' }, MODES.filter(([m]) => !['credit', 'installment'].includes(m) || can('sales.credit')).map(([m, label]) =>
    h('label', h('input', { type: 'radio', name: 'pay-mode', value: m, checked: m === mode, onchange: () => { mode = m; draw(); } }), h('span', label))));

  function paintTotal() {
    total.textContent = fmt.money(due(), { unit: true });
    covered.hidden = !q.credit_used;
    covered.textContent = q.credit_used ? `از ${fmt.money(q.total, { unit: true })}، مبلغ ${fmt.money(q.credit_used, { unit: true })} از بستانکاری مشتری کم شد.` : '';
  }
  async function refresh() {
    const me = ++turn;
    try {
      const next = await quote(asked(view?.ask?.() ?? { payments: [] }));
      if (me !== turn || closed) return;
      q = next; say(null); paintTotal(); view.update?.();
    } catch (e) { if (me === turn && !closed) { say(e.message); view.update?.(); } }
  }

  // Every view gives: el, pay() → {payments, change, …} or throws a text for the user; and may give ask() for the quote and update().
  const views = {
    cash() {
      const was = old.find(p => p.method === 'cash'), box = select(cashboxes, { value: was?.fund_id ?? cashboxes[0]?.id }), given = moneyInput({ value: due(), class: 'big' });
      const change = h('div', { class: 'pay-change', role: 'status' }), keepRest = checkbox('بقیه پول نزد ما بماند (بستانکار شود)', { onchange: paint });
      function paint() {
        const rest = (given.value ?? 0) - due();
        keepRest.hidden = !named || rest <= 0;
        change.className = `pay-change ${rest < 0 ? 'bad' : ''}`;
        change.replaceChildren(...(rest === 0 ? [] : [h('span', rest > 0 ? 'بقیه پول مشتری' : credit ? 'به حساب مشتری می‌ماند' : 'کم است'), h('strong', fmt.money(Math.abs(rest), { unit: true }))]));
      }
      let touched = false;
      given.addEventListener('input', () => { touched = true; paint(); });
      paint();
      return {
        el: [h('div', { class: 'form', style: { '--cols': 2 } }, field('مبلغی که مشتری داد', given), field('صندوق', box)), keepRest, change], focus: given,
        update: () => { if (!touched) given.value = due(); paint(); },
        pay() {
          const amount = given.value ?? 0, rest = amount - due();
          if (rest < 0 && !credit) throw named ? 'مبلغ کم است و شما اجازه فروش نسیه ندارید.' : 'مبلغ کم است. برای فروش نسیه، اول مشتری را انتخاب کنید.';
          if (amount && !box.value) throw 'صندوقی برای شما تعریف نشده است.';
          const kept = named && rest > 0 && keepRest.checked;
          return { payments: amount ? [{ method: 'cash', fund_type: 'cashbox', fund_id: box.value, amount: kept ? amount : Math.min(amount, due()), tracking_no: '' }] : [], change: kept ? 0 : Math.max(0, rest) };
        },
      };
    },
    bank(method) {
      const was = old.find(p => p.method === method), pos = method === 'card' && banks.some(b => b.has_pos), list = pos ? banks.filter(b => b.has_pos || b.id === was?.fund_id) : banks;
      const bank = select(list, { value: was?.fund_id ?? list[0]?.id }), tracking = textInput({ value: was?.tracking_no ?? '', dir: 'ltr', inputmode: 'numeric' });
      return {
        el: list.length ? h('div', { class: 'form', style: { '--cols': 2 } }, field('شماره پیگیری', tracking, { hint: 'اختیاری' }), field('حساب بانکی', bank)) : h('p', 'هنوز حساب بانکی تعریف نشده است. از بخش «صندوق‌ها و بانک‌ها» یک حساب بسازید.'), focus: tracking,
        pay() {
          if (!bank.value) throw 'حساب بانکی را انتخاب کنید.';
          return { payments: due() ? [{ method, fund_type: 'bank', fund_id: bank.value, amount: due(), tracking_no: tracking.value.trim() }] : [] };
        },
      };
    },
    rows(value) {
      const ed = paymentEditor({ total: due(), allowCredit: credit, value });
      return {
        el: [mode === 'check' && !named && h('p', { class: 'hint' }, 'برای گرفتن چک، اول مشتری را انتخاب کنید.'), ed], focus: ed,
        update: () => { ed.total = due(); },
        pay() {
          const paid = due() - ed.remaining, over = named && ed.remaining < 0; // more than the total stays as credit, after a question
          if (over) ed.total = paid;
          const good = ed.validate();
          if (over) ed.total = due();
          if (!good) throw 'ردیف‌های پرداخت را اصلاح کنید.';
          return { payments: ed.value };
        },
      };
    },
    credit() {
      const date = dateInput({ value: cart.due_date });
      return {
        el: credit ? h('div', { class: 'stack' }, h('p', `همه مبلغ به حساب «${cart.customer.name}» می‌رود.`), h('div', { class: 'form', style: { '--cols': 2 } }, field('تاریخ سررسید', date, { hint: 'اختیاری؛ برای یادآوری' }))) : h('p', 'برای فروش نسیه، اول مشتری را انتخاب کنید.'),
        focus: credit ? date : null,
        pay() { if (!credit) throw 'برای فروش نسیه، اول مشتری را انتخاب کنید.'; return { payments: [], due_date: date.value ?? '' }; },
      };
    },
    installment() {
      if (!named) return { el: h('p', 'برای فروش قسطی، اول مشتری را انتخاب کنید.'), pay() { throw 'برای فروش قسطی، اول مشتری را انتخاب کنید.'; } };
      const was = cart.installment;
      let manual = was?.rows ?? null, fee = was ? { rate: null, amount: was.fee } : { rate: 0, amount: null };
      const down = paymentEditor({ total: q.total, allowCredit: true, value: old.length ? old : [{ method: 'cash', amount: null }] });
      const count = numberInput({ value: was?.rows.length ?? 3 }), start = dateInput({ value: was?.rows[0]?.due_date ?? jalali.addMonths(cart.doc_date ?? jalali.today(), 1) }), months = numberInput({ value: 1 });
      const feeBox = discountInput({ ...fee, label: 'کارمزد', onchange: v => { fee = v; refresh(); } });
      let typing = false; // a new plan must not replace a row under the user's hands
      const table = h('div', { oninput: () => { typing = true; }, onchange: () => { typing = false; } }), again = button('تقسیم دوباره', { icon: 'refresh', ghost: true, onclick: () => { manual = null; refresh(); } });
      for (const i of [count, start, months]) i.addEventListener('change', () => { manual = null; refresh(); });
      down.addEventListener('change', () => { if (down.contains(document.activeElement)) refresh(); });
      const plan = () => ({ count: count.value ?? 0, first_due: start.value ?? '', interval_months: months.value ?? 0, fee: fee.rate === null ? fee.amount ?? 0 : 0, fee_rate: fee.rate, rows: manual ?? [] });
      const drawPlan = () => {
        if (typing) return;
        const at = [...table.querySelectorAll('input')].indexOf(document.activeElement);
        const rows = manual ?? q.plan ?? [];
        const edit = (i, k, v) => { manual = rows.map((r, n) => n === i ? { ...r, [k]: v } : r); setTimeout(refresh); };
        table.replaceChildren(rows.length ? h('div', { class: 'table-wrap' }, h('table', { class: 'lines' }, h('thead', h('tr', h('th', 'قسط'), h('th', 'سررسید'), h('th', `مبلغ (${fmt.money(rows.reduce((s, r) => s + (r.amount ?? 0), 0), { unit: true })})`))),
          h('tbody', rows.map((r, i) => h('tr', h('td', { class: 'n' }, fmt.num(i + 1)), h('td', dateInput({ value: r.due_date, 'aria-label': `سررسید قسط ${i + 1}`, onchange: e => edit(i, 'due_date', e.target.value ?? '') })),
            h('td', moneyInput({ value: r.amount, 'aria-label': `مبلغ قسط ${i + 1}`, onchange: e => edit(i, 'amount', e.target.value ?? 0) }))))))) : '');
        again.hidden = !manual;
        if (at >= 0) { const i = table.querySelectorAll('input')[at]; i?.focus(); i?.select(); }
      };
      const ask = () => ({ payments: down.value, installment: plan() });
      return {
        el: h('div', { class: 'stack' }, h('div', h('h3', 'پیش‌پرداخت'), down), h('div', { class: 'form', style: { '--cols': 4 } }, field('تعداد قسط', count), field('اولین قسط', start), field('فاصله (ماه)', months), field('کارمزد باقی‌مانده', feeBox)), table, again),
        focus: count, ask, update: () => { down.total = due(); drawPlan(); },
        async pay() {
          await refresh();
          if (!problem.hidden) throw problem.textContent;
          if (!down.validate()) throw 'ردیف‌های پیش‌پرداخت را اصلاح کنید.';
          return ask();
        },
      };
    },
  };
  function draw() {
    say(null);
    view = mode === 'cash' ? views.cash() : mode === 'card' || mode === 'transfer' ? views.bank(mode) : mode === 'check' ? views.rows(old.some(p => p.method === 'check') ? old : [{ method: 'check', amount: due() }])
      : mode === 'mixed' ? views.rows(old.length ? old : null) : mode === 'credit' ? views.credit() : views.installment();
    body.replaceChildren(...[view.el].flat().filter(Boolean));
    if (dialog && view.focus) { const f = view.focus.matches?.('input') ? view.focus : view.focus.querySelector?.('input') ?? view.focus.control; f?.focus(); f?.select?.(); }
    refresh();
  }
  const finish = async print => {
    say(null);
    try {
      const { change = 0, ...pay } = await view.pay();
      if (await save(asked(pay), { print, change })) dialog.close();
    } catch (e) { if (typeof e === 'string') say(e); else throw e; }
  };
  const saveBtn = button('ثبت (F9)', { primary: true, run: () => finish(false) }), printBtn = button('ثبت و چاپ (F10)', { icon: 'print', run: () => finish(true) });
  const keys = e => { // on the document: focus may be nowhere after a clicked button has gone
    const b = { F9: saveBtn, F10: printBtn }[e.key];
    if (!b || [...document.querySelectorAll('dialog[open]')].at(-1) !== dialog.el) return;
    e.preventDefault(); e.stopImmediatePropagation();
    document.activeElement?.blur(); // a field reports its last text on leaving
    b.click();
  };
  let dialog = null;
  dialog = modal({ title: cart.id && cart.status === 'posted' ? `پرداخت فاکتور ${cart.number}` : 'پرداخت', width: 720, onclose: () => { closed = true; document.removeEventListener('keydown', keys, true); }, body: h('div', { class: 'pay-dialog' }, h('div', { class: 'pay-due' }, h('span', 'مبلغ قابل پرداخت'), total), covered, useCredit, radios, body, problem, h('div', { class: 'pay-actions' }, saveBtn, printBtn, h('span', { class: 'hint' }, 'با کلیدهای جهت روی روش پرداخت، روش عوض می‌شود.'))) });
  document.addEventListener('keydown', keys, true);
  enterNext(body, () => busy(saveBtn, () => finish(false)));
  paintTotal(); draw();
  return dialog;
}

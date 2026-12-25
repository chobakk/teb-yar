// دوره‌های مالی: list, close, reopen, formal closing and opening entries.
import { h, api, fmt, can, icon, badge, button, card, pageHead, dataTable, modal, form, confirmBox, toast, jalali, clearLookups } from '../ui.js';
import { money } from './journal.js';

const STATE = { ok: ['check', 'درست است', 'ok'], warn: ['alert', 'توجه', 'warn'], bad: ['ban', 'مانع بستن', 'bad'] };

export default {
  title: 'دوره‌های مالی',
  async render(el) {
    const edit = can('accounting.close'), notes = h('div');
    const table = dataTable({
      exportName: 'دوره‌های مالی', empty: 'هنوز دوره‌ای نیست. با اولین سند، دورهٔ سال جاری خودش ساخته می‌شود.',
      load: async () => {
        const r = await api.get('/api/periods');
        notes.replaceChildren(...r.warnings.map(w => h('p', { class: 'form-error', role: 'status' }, w)));
        return r.rows.reverse();
      },
      columns: [
        { key: 'name', label: 'دوره' }, { key: 'start_date', label: 'از', type: 'date' }, { key: 'end_date', label: 'تا', type: 'date' },
        { key: 'status', label: 'وضعیت', type: 'badge', tones: { open: ['باز', 'info'], closed: ['بسته', 'ok'] } },
        { key: 'entries', label: 'سندها', type: 'num' }, can('accounting.reports') && { key: 'net_profit', label: 'سود (زیان) خالص', type: 'money' },
        { key: 'closed_at', label: 'بسته شده', render: r => r.closed_at ? `${fmt.dateTime(r.closed_at)}، ${r.closed_by_name}` : '' },
      ],
      actions: edit ? [
        { label: 'بستن دوره', show: r => r.status === 'open' && r.entries > 0 && r.end_date < jalali.today(), run: close },
        { label: 'اختتامیه و افتتاحیه', show: r => r.status === 'closed' && !r.has_opening, run: openingPair },
        { label: 'باز کردن', show: r => r.status === 'closed', run: reopen },
        { label: 'ویرایش', icon: 'edit', run: r => editor(r) },
        { label: 'حذف', icon: 'trash', danger: true, show: r => !r.entries, run: remove },
      ] : [],
    });
    const done = async text => { clearLookups(); toast(text); await table.reload(); };

    function editor(p) {
      const last = table.rows[0], from = p?.start_date ?? (last ? jalali.addDays(last.end_date, 1) : jalali.yearRange(jalali.fromISO(jalali.today()).jy)[0]), year = jalali.fromISO(from);
      const f = form([
        { name: 'name', label: 'نام دوره', required: true, value: p?.name ?? `سال مالی ${year.jy}`, span: 'full' },
        { name: 'start_date', label: 'از تاریخ', type: 'date', required: true, value: from, disabled: p?.entries > 0 },
        { name: 'end_date', label: 'تا تاریخ', type: 'date', required: true, value: p?.end_date ?? jalali.yearRange(year.jy)[1], disabled: p?.entries > 0, validate: (v, all) => v < all.start_date ? 'پایان دوره پیش از شروع آن است.' : null },
      ]);
      modal({ title: p ? `ویرایش ${p.name}` : 'دورهٔ جدید', width: 460, body: [f, p?.entries > 0 && h('p', { class: 'hint' }, 'در این دوره سند ثبت شده است؛ فقط نام آن عوض می‌شود.')],
        actions: [{ label: 'ذخیره', primary: true, run: async close => {
          if (!f.validate()) return;
          p ? await api.put(`/api/periods/${p.id}`, f.values()) : await api.post('/api/periods', f.values());
          close(); await done('دوره ذخیره شد.');
        } }, { label: 'انصراف' }] });
    }

    async function close(p) {
      const r = await api.get(`/api/periods/${p.id}/checks`), blocked = r.checks.some(k => k.state === 'bad'), warned = r.checks.some(k => k.state === 'warn');
      modal({ title: `بستن ${p.name}`, width: 560, body: [
        h('ul', { class: 'stack', style: { gap: '8px' } }, r.checks.map(k => h('li', { style: { display: 'flex', gap: '8px', alignItems: 'start' } }, badge(STATE[k.state][1], STATE[k.state][2]),
          h('span', k.text || k.title, k.link && [' ', h('a', { href: k.link }, 'دیدن')])))),
        h('dl', { class: 'kv' }, h('dt', r.net_profit < 0 ? 'زیان خالص دوره' : 'سود خالص دوره'), h('dd', money(Math.abs(r.net_profit))), h('dt', 'برداشت مالک'), h('dd', money(r.drawings))),
        !blocked && h('p', `درآمد، هزینه و برداشت مالک به «سود و زیان انباشته» می‌رود و سند آن به تاریخ ${fmt.date(p.end_date)} ثبت می‌شود. بعد از بستن، هیچ سندی با تاریخ این دوره ثبت یا ویرایش نمی‌شود. هر وقت لازم شد، با نوشتن دلیل دوباره بازش کنید.`),
      ], actions: blocked ? [{ label: 'باشد', primary: true }] : [{ label: warned ? 'با وجود هشدارها ببند' : 'بستن دوره', primary: true, run: async close => {
        await api.post(`/api/periods/${p.id}/close`, { accept_warnings: warned });
        close(); await done(`${p.name} بسته شد.`);
      } }, { label: 'انصراف' }] });
    }

    async function openingPair(p) {
      if (!await confirmBox(`برای ${p.name} سند اختتامیه و سند افتتاحیه ثبت شود؟\nهر دو سند به تاریخ اولین روز دورهٔ بعد (${fmt.date(jalali.addDays(p.end_date, 1))}) ثبت می‌شوند و همدیگر را خنثی می‌کنند؛ مانده هیچ حسابی عوض نمی‌شود.`, { title: 'اختتامیه و افتتاحیه', okLabel: 'ثبت دو سند' })) return;
      const r = await api.post(`/api/periods/${p.id}/opening`);
      await done('سند اختتامیه و افتتاحیه ثبت شد.');
      modal({ title: 'دو سند ثبت شد', width: 420, body: h('p', h('a', { href: `#/journal/${r.closing_id}` }, 'سند اختتامیه'), ' و ', h('a', { href: `#/journal/${r.opening_id}` }, 'سند افتتاحیه'), ' آمادهٔ دیدن و چاپ است.'), actions: [{ label: 'باشد', primary: true }] });
    }

    async function reopen(p) {
      const ok = await confirmBox(`${p.name} دوباره باز شود؟\nسندهای بستن حساب‌ها برگشت می‌خورد و دوباره می‌توان در این دوره سند ثبت یا ویرایش کرد. بعد از اصلاح، دوره را دوباره ببندید.`, { danger: true, reason: true, title: 'باز کردن دوره', okLabel: 'باز کردن دوره' });
      if (!ok) return;
      await api.post(`/api/periods/${p.id}/reopen`, ok);
      await done(`${p.name} باز شد.`);
    }
    async function remove(p) {
      if (!await confirmBox(`«${p.name}» حذف شود؟ سندی در آن نیست.`, { danger: true, okLabel: 'حذف' })) return;
      await api.del(`/api/periods/${p.id}`);
      await done('دوره حذف شد.');
    }

    el.append(pageHead('دوره‌های مالی', { sub: 'دورهٔ هر سال با اولین سند آن خودش ساخته می‌شود.', actions: edit ? [button('دورهٔ جدید', { icon: 'plus', primary: true, onclick: () => editor() })] : [] }), notes, table,
      card('بستن سال چه می‌کند؟', h('ul', { class: 'stack', style: { gap: '6px' } }, [
        'بستن دوره درآمد، هزینه و برداشت مالک را صفر می‌کند و سود یا زیان را به «سود و زیان انباشته» می‌برد. گزارش سود و زیان سال بسته همچنان همان سود را نشان می‌دهد.',
        'مانده صندوق، بانک، کالا، مشتری و تأمین‌کننده خودش به سال بعد می‌رسد و لازم نیست چیزی را دوباره وارد کنید.',
        'سند اختتامیه و افتتاحیه فقط برای پرونده و دفتر قانونی است. هر دو در اولین روز سال بعد ثبت می‌شوند تا مانده‌ها در هیچ روزی صفر نشود، و دفترها و صورت‌های مالی آن‌ها را حساب نمی‌کنند.',
        'دوره‌ها از قدیمی به جدید بسته و از جدید به قدیمی باز می‌شوند.',
      ].map(t => h('li', { style: { display: 'flex', gap: '8px' } }, icon('info', 16), h('span', t))))));
  },
};

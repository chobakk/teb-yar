// The update card, on the pages «درباره برنامه» and «پشتیبان‌گیری و به‌روزرسانی».
import { h, api, fmt, icon, button, busy, card, checkbox, confirmBox, modal, toast } from '../ui.js';

export const size = b => b >= 1048576 ? `${fmt.num(Math.round(b / 104857.6) / 10)} مگابایت` : `${fmt.num(Math.max(1, Math.round(b / 1024)))} کیلوبایت`;
export const line = (tone, name, ...text) => h('p', { style: { display: 'flex', gap: '8px', alignItems: 'flex-start', color: `var(--${tone})` } }, icon(name), h('span', { style: { minWidth: 0, overflowWrap: 'anywhere' } }, text));
export const installing = () => modal({ title: 'در حال نصب نسخه جدید', locked: true, width: 440, body: line('info', 'info', 'نسخه جدید نصب شد. برنامه خودش بسته و چند ثانیه بعد دوباره باز می‌شود. اگر باز نشد، آن را مثل همیشه اجرا کنید.') });

export async function updateCard() {
  let data = await api.get('/api/update'), timer = 0;
  const box = h('div', { class: 'stack' });
  const refresh = async () => { data = await api.get('/api/update'); draw(); };
  const check = button('بررسی نسخه جدید', { icon: 'refresh', run: async () => {
    const { release } = await api.post('/api/update/check');
    if (!release) toast('آخرین نسخه را دارید.', 'info');
    await refresh();
  } });
  async function poll() {
    clearTimeout(timer);
    if (!box.isConnected) return; // the page was left
    await refresh().catch(() => {});
  }
  function draw() {
    const { phase, release, done, total, error } = data.state;
    const progress = h('progress', { max: total || 1, value: done, style: { width: '100%' }, 'aria-label': 'پیشرفت دریافت' });
    progress.value = done;
    box.replaceChildren(
      h('dl', { class: 'kv' }, h('dt', 'نسخه فعلی'), h('dd', h('span', { class: 'ltr' }, data.version)), h('dt', 'آخرین بررسی'), h('dd', fmt.dateTime(data.last_check) || 'هنوز بررسی نشده')),
      error ? line('bad', 'alert', error) : '',
      release ? h('div', { class: 'stack' }, h('h3', 'نسخه ', h('span', { class: 'ltr' }, release.version), ' آماده است'), h('p', { class: 'hint' }, [fmt.date(release.published_at), size(release.size)].filter(Boolean).join(' · ')),
        release.notes && h('div', { dir: 'auto', style: { whiteSpace: 'pre-line', maxHeight: '220px', overflow: 'auto' } }, release.notes)) : '',
      phase === 'downloading' ? h('div', progress, h('p', { class: 'hint' }, `${size(done)} از ${size(total)}`)) : '',
      phase === 'ready' ? line('ok', 'check', 'نسخه جدید دریافت و بررسی شد. پیش از نصب، از اطلاعات پشتیبان گرفته می‌شود.') : '',
      h('div', { class: 'toolbar' }, phase === 'ready' ? button('نصب و اجرای دوباره برنامه', { primary: true, icon: 'check', run: async () => {
        if (!await confirmBox('پیش از نصب، کارهای نیمه‌تمام را ذخیره کنید. برنامه بسته و دوباره باز می‌شود.', { title: 'نصب نسخه جدید', okLabel: 'نصب کن' })) return;
        try { await api.post('/api/update/apply'); } catch (e) { await refresh(); throw e; }
        installing();
      } }) : phase === 'downloading' ? button('لغو دریافت', { icon: 'close', run: async () => { await api.post('/api/update/cancel'); await poll(); } })
        : release ? button('دریافت نسخه جدید', { primary: true, icon: 'download', run: async () => { await api.post('/api/update/download'); await poll(); } }) : null,
      phase !== 'downloading' && check));
    clearTimeout(timer);
    if (phase === 'downloading') timer = setTimeout(poll, 500);
  }
  const auto = checkbox('روزی یک بار خودکار بررسی شود (بدون اینترنت پیامی نشان نمی‌دهد)', { checked: data.auto });
  auto.addEventListener('change', () => busy(auto.control, async () => { try { await api.put('/api/backup/settings', { update_auto_check: auto.checked ? '1' : '0' }); toast('ذخیره شد.'); } catch (e) { auto.checked = !auto.checked; throw e; } }));
  draw();
  return card('نسخه برنامه', box, h('div', { style: { marginBlockStart: '10px' } }, auto));
}

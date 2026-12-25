import { state, h, api, fmt, icon, button, badge, busy, card, checkbox, confirmBox, dataTable, field, form, modal, numberInput, pageHead, tabs, textInput, toast } from '../ui.js';

const KINDS = { manual: ['دستی', 'info'], start: ['خودکار (باز شدن برنامه)', 'muted'], exit: ['خودکار (بستن برنامه)', 'muted'], 'before-update': ['پیش از به‌روزرسانی', 'muted'], 'before-restore': ['پیش از بازیابی', 'muted'], unknown: ['نامشخص', 'muted'] };
const WORD = 'بازیابی';
const size = b => b >= 1048576 ? `${fmt.num(Math.round(b / 104857.6) / 10)} مگابایت` : `${fmt.num(Math.max(1, Math.round(b / 1024)))} کیلوبایت`;
const line = (tone, name, ...text) => h('p', { style: { display: 'flex', gap: '8px', alignItems: 'flex-start', color: `var(--${tone})` } }, icon(name), h('span', { style: { minWidth: 0, overflowWrap: 'anywhere' } }, text));
const path = p => h('span', { class: 'ltr', style: { overflowWrap: 'anywhere' } }, p);

export default {
  title: 'پشتیبان‌گیری و به‌روزرسانی',
  async render(el, { query }) {
    let alive = true, timer = 0, info = await api.get('/api/backup');
    const reloaders = [];
    const reload = async () => { info = await api.get('/api/backup'); reloaders.forEach(f => f()); };

    // ---------- backup ----------
    function folderState(f) {
      if (f.failed_at) return line('bad', 'alert', `آخرین پشتیبان‌گیری (${fmt.dateTime(f.failed_at)}) انجام نشد. ${f.message} `, f.last_ok ? `آخرین نسخه سالم: ${fmt.dateTime(f.last_ok)}` : 'در این پوشه هنوز هیچ نسخه سالمی نیست.');
      if (!f.last_ok) return line('bad', 'alert', 'هنوز در این پوشه پشتیبان گرفته نشده است.');
      const days = Math.floor((Date.now() - new Date(f.last_ok.replace(' ', 'T'))) / 86400000);
      if (!f.found) return line('warn', 'alert', `آخرین پشتیبان ${fmt.dateTime(f.last_ok)} گرفته شده، ولی پوشه الان در دسترس نیست. فلش یا هارد وصل است؟`);
      if (days >= 3 && info.changed) return line('warn', 'alert', `آخرین پشتیبان ${days} روز پیش گرفته شده و بعد از آن اطلاعات تغییر کرده است.`);
      return line('ok', 'check', `آخرین پشتیبان: ${fmt.dateTime(f.last_ok)}`, info.changed ? '. بعد از آن اطلاعات تغییر کرده است.' : '. همه تغییرها در آن هست.');
    }
    const openFolder = second => button('باز کردن پوشه', { icon: 'arrow-left', ghost: true, run: () => api.post('/api/backup/open-folder', { second }) });
    function statusCard() {
      const box = h('div', { class: 'stack' });
      const now = button('همین حالا پشتیبان بگیر', { primary: true, icon: 'download', run: async () => {
        try { const r = await api.post('/api/backup', {}); toast(`پشتیبان ساخته و بررسی شد: ${r.path.split(/[\\/]/).pop()}`); } finally { await reload(); }
      } });
      const other = button('در پوشه دیگر…', { icon: 'file', onclick: () => {
        const input = folderInput('');
        const f = field('پوشه', input, { required: true, hint: 'مثلاً یک فلش: E:\\' });
        modal({ title: 'پشتیبان در پوشه دیگر', body: h('div', { class: 'form', style: { '--cols': 1 } }, f), actions: [{ label: 'پشتیبان بگیر', primary: true, run: async close => {
          if (!input.value) { f.error('پوشه را انتخاب کنید.'); return; }
          const r = await api.post('/api/backup', { dir: input.value });
          close(); toast(`پشتیبان ساخته و بررسی شد: ${r.path}`); reload();
        } }, { label: 'انصراف' }] });
      } });
      const draw = () => box.replaceChildren(
        ...info.folders.map(f => h('div', h('div', { style: { display: 'flex', flexWrap: 'wrap', gap: '2px 8px', alignItems: 'center' } }, h('strong', f.second ? 'پوشه دوم' : 'پوشه اصلی'), path(f.dir), openFolder(f.second)), folderState(f))),
        info.folders.length < 2 ? line('warn', 'alert', 'پوشه دوم انتخاب نشده است. اگر رایانه خراب یا دزدیده شود، پشتیبانِ همین رایانه هم از دست می‌رود.') : '',
        info.settings.backup_auto === '1' ? '' : line('warn', 'alert', 'پشتیبان‌گیری خودکار خاموش است.'));
      draw(); reloaders.push(draw);
      return card('وضعیت', box, h('div', { class: 'toolbar', style: { marginBlockStart: '14px' } }, now, other));
    }
    /** Path box with the Windows folder window beside it. */
    function folderInput(value, placeholder) {
      const input = textInput({ value, dir: 'ltr', placeholder }), pick = button('انتخاب…', { run: async () => {
        const r = await api.post('/api/backup/pick-folder');
        if (r.path) { input.value = r.path; input.dispatchEvent(new Event('change', { bubbles: true })); }
      } });
      const box = h('div', { style: { display: 'flex', gap: '8px' } }, input, pick);
      Object.defineProperty(box, 'value', { get: () => input.value.trim(), set: v => { input.value = v ?? ''; } });
      return box;
    }
    function settingsCard() {
      const s = info.settings;
      const f = form([
        { name: 'backup_dir', label: 'پوشه اصلی', type: 'custom', input: folderInput(s.backup_dir, info.default_dir), hint: 'خالی بماند، در پوشه Documents ذخیره می‌شود.' },
        { name: 'backup_dir2', label: 'پوشه دوم (فلش، هارد جدا یا فضای ابری)', type: 'custom', input: folderInput(s.backup_dir2), hint: 'برای نسخه ابری، پوشه OneDrive یا Google Drive همین رایانه را انتخاب کنید تا هر پشتیبان خودبه‌خود در اینترنت هم ذخیره شود.' },
        { name: 'backup_auto', label: 'پشتیبان خودکار: روزی یک بار هنگام باز شدن برنامه، و هنگام بستن آن اگر اطلاعات تغییر کرده باشد', type: 'checkbox', value: s.backup_auto === '1' },
        { name: 'backup_keep', label: 'چند پشتیبان خودکارِ آخر بماند', type: 'custom', required: true, input: numberInput({ value: Number(s.backup_keep) }), hint: 'پشتیبان‌های دستی هیچ‌وقت خودکار پاک نمی‌شوند.' },
      ], { columns: 1 });
      const save = button('ذخیره', { primary: true, run: async () => {
        if (!f.validate()) return;
        const v = f.values();
        await api.put('/api/backup/settings', { ...v, backup_auto: v.backup_auto ? '1' : '0', backup_keep: String(v.backup_keep) });
        toast('تنظیمات پشتیبان ذخیره شد.'); await reload();
        f.set({ backup_dir: info.settings.backup_dir, backup_dir2: info.settings.backup_dir2 });
      } });
      f.addEventListener('formsubmit', () => save.click());
      return card('پوشه‌ها و پشتیبان خودکار', h('div', { class: 'stack' }, f, h('div', save)));
    }

    // ---------- restore ----------
    function askRestore({ path: file, name, at }) {
      const word = textInput({ autocomplete: 'off' }), f = field(`برای تأیید بنویسید: ${WORD}`, word, { required: true });
      word.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); word.dispatchEvent(new CustomEvent('formsubmit', { bubbles: true })); } });
      modal({ title: 'بازیابی اطلاعات', width: 480, body: [
        h('p', 'همه اطلاعات برنامه به حالت این فایل برمی‌گردد:'),
        h('p', { class: 'strong' }, path(name), at && ` (${fmt.dateTime(at)})`),
        line('bad', 'alert', 'هر چه بعد از این پشتیبان ثبت شده، از برنامه حذف می‌شود و همه کاربران باید دوباره وارد شوند.'),
        h('p', { class: 'hint' }, 'پیش از بازیابی، یک نسخه از اطلاعات فعلی در پوشه اصلی پشتیبان ذخیره می‌شود تا اگر پشیمان شدید همان را برگردانید.'), f],
      actions: [{ label: 'بازیابی', danger: true, run: async close => {
        if (word.value.trim() !== WORD) { f.error(`کلمه «${WORD}» را درست بنویسید.`); word.focus(); return; }
        const r = await api.post('/api/backup/restore', { path: file, confirm: WORD });
        close();
        const leave = () => { sessionStorage.removeItem('token'); location.reload(); };
        modal({ title: 'بازیابی انجام شد', locked: true, width: 460, onclose: leave, body: [line('ok', 'check', 'اطلاعات بازیابی شد. برای ادامه دوباره وارد شوید.'), h('p', { class: 'hint' }, 'نسخه پیش از بازیابی اینجاست: ', path(r.safety_copy))], actions: [{ label: 'ورود به برنامه', primary: true }] });
      } }, { label: 'انصراف' }] });
    }
    const base = p => p.split(/[\\/]/).pop();
    /** Buttons for a file from anywhere: chosen (sent to the program) or by its full path. */
    function anyFile({ ext, choose, title, hint, upload, done }) {
      const file = h('input', { type: 'file', accept: ext, hidden: true });
      const pick = button(choose, { icon: 'upload', onclick: () => file.click() });
      file.addEventListener('change', () => busy(pick, async () => {
        const f = file.files[0];
        file.value = '';
        if (f) await done({ path: (await api.upload(upload, f)).path, name: f.name });
      }));
      const typed = button('نوشتن مسیر فایل', { ghost: true, onclick: () => {
        const input = textInput({ dir: 'ltr' }), f = field('مسیر کامل فایل', input, { required: true, hint });
        input.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); input.dispatchEvent(new CustomEvent('formsubmit', { bubbles: true })); } });
        modal({ title, body: f, actions: [{ label: 'ادامه', primary: true, run: async close => {
          const p = input.value.trim().replace(/^"|"$/g, '');
          if (!p) { f.error('مسیر فایل را بنویسید.'); return; }
          if (ext === '.db') { const r = await api.post('/api/backup/check', { path: p }); if (!r.ok) { f.error(r.message); return; } }
          close(); await done({ path: p, name: base(p) });
        } }, { label: 'انصراف' }] });
      } });
      return [pick, file, typed];
    }
    const health = new Map(); // path+size → result, so a reload does not read the files again
    function filesTable() {
      const cells = new Map();
      const show = (r, cell) => { const k = health.get(r.path + r.size); cell.replaceChildren(k ? badge(k.ok ? 'سالم' : k.message, k.ok ? 'ok' : 'bad') : h('span', { class: 'muted' }, 'در نوبت بررسی…')); };
      const table = dataTable({
        title: 'پشتیبان‌های موجود', rows: info.files, pageSize: 20, empty: 'در پوشه‌های پشتیبان هنوز فایلی نیست.',
        toolbar: anyFile({ ext: '.db', choose: 'بازیابی از فایل دیگر', title: 'بازیابی از مسیر فایل', hint: 'مثل E:\\TebYar-1405-10-05-1430.db', upload: '/api/backup/upload', done: askRestore }),
        columns: [{ key: 'at', label: 'تاریخ', type: 'datetime' }, { key: 'name', label: 'نام فایل', render: r => h('span', { class: 'ltr nowrap', title: r.path }, r.name) }, { key: 'dir', label: 'پوشه', render: r => r.dir === info.folders[0].dir ? 'اصلی' : 'دوم' },
          { key: 'kind', label: 'نوع', type: 'badge', tones: KINDS }, { key: 'size', label: 'حجم', render: r => size(r.size) },
          { key: 'health', label: 'سلامت', sortable: false, render: r => { const c = h('span'); cells.set(r.path, c); show(r, c); return c; } }],
        actions: [{ label: 'بازیابی این نسخه', icon: 'undo', run: askRestore }],
      });
      let round = 0;
      async function check() { // one file at a time: each is read completely
        const me = ++round;
        for (const r of info.files) {
          if (!alive || me !== round) return;
          if (!health.has(r.path + r.size)) health.set(r.path + r.size, await api.post('/api/backup/check', { path: r.path }).catch(e => ({ ok: false, message: e.message })));
          if (cells.has(r.path)) show(r, cells.get(r.path));
        }
      }
      reloaders.push(() => { cells.clear(); table.setRows(info.files); check(); });
      check();
      return table;
    }
    const backupTab = () => h('div', { class: 'stack' }, h('div', { class: 'cols', style: { '--min': '420px' } }, statusCard(), settingsCard()), filesTable());

    // ---------- update ----------
    async function updateTab(panel) {
      let data = await api.get('/api/update');
      const box = h('div', { class: 'stack' });
      const refresh = async () => { data = await api.get('/api/update'); draw(); };
      const installing = () => modal({ title: 'در حال نصب نسخه جدید', locked: true, width: 440, body: line('info', 'info', 'نسخه جدید نصب شد. برنامه خودش بسته و چند ثانیه بعد دوباره باز می‌شود. اگر باز نشد، آن را مثل همیشه اجرا کنید.') });
      const check = button('بررسی نسخه جدید', { icon: 'refresh', run: async () => {
        const { release } = await api.post('/api/update/check');
        if (!release) toast('آخرین نسخه را دارید.', 'info');
        await refresh();
      } });
      async function poll() {
        clearTimeout(timer);
        if (!alive || !box.isConnected) return;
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
      const auto = checkbox('روزی یک بار خودکار بررسی شود (بدون اینترنت پیامی نشان نمی‌دهد)', { checked: info.settings.update_auto_check === '1' });
      auto.addEventListener('change', () => busy(auto.control, async () => { try { await api.put('/api/backup/settings', { update_auto_check: auto.checked ? '1' : '0' }); toast('ذخیره شد.'); } catch (e) { auto.checked = !auto.checked; throw e; } }));
      function tokenCard() {
        const input = textInput({ type: 'password', dir: 'ltr', autocomplete: 'off' }), status = h('p');
        const send = async (value, text) => { await api.put('/api/backup/settings', { update_token: value }); input.value = ''; toast(text); info = await api.get('/api/backup'); paint(); };
        const remove = button('حذف توکن', { icon: 'trash', danger: true, run: () => send('', 'توکن حذف شد.') });
        const paint = () => { status.replaceChildren(info.token_set ? badge('توکن ذخیره شده است', 'ok') : badge('توکنی ثبت نشده است')); remove.hidden = !info.token_set; };
        paint();
        const f = field('توکن دسترسی', input, { hint: 'فقط وقتی لازم است که محل انتشار برنامه در GitHub خصوصی باشد. توکنی بسازید که فقط اجازه خواندن (Contents: Read-only) داشته باشد. توکن هیچ‌جا نشان داده نمی‌شود، ولی داخل فایل‌های پشتیبان هست؛ آن فایل‌ها را به کسی ندهید.' });
        return card('دسترسی به مخزن خصوصی', h('div', { class: 'stack' }, status, f, h('div', { class: 'toolbar' }, button('ذخیره توکن', { run: async () => { if (!input.value.trim()) { f.error('توکن را وارد کنید.'); return; } await send(input.value.trim(), 'توکن ذخیره شد.'); } }), remove)));
      }
      const fromFile = anyFile({ ext: '.exe', choose: 'انتخاب فایل TebYar.exe', title: 'نصب از مسیر فایل', hint: 'مثل E:\\TebYar.exe', upload: '/api/update/upload', done: async f => {
        if (!await confirmBox(`برنامه با فایل «${f.name}» به‌روز شود؟ اول از اطلاعات پشتیبان گرفته می‌شود و بعد برنامه بسته و دوباره باز می‌شود.`, { title: 'نصب از فایل', okLabel: 'نصب کن' })) return;
        await api.post('/api/update/file', { path: f.path }); installing();
      } });
      panel.append(h('div', { class: 'cols', style: { '--min': '400px' } }, card('نسخه برنامه', box, h('div', { style: { marginBlockStart: '10px' } }, auto)),
        h('div', { class: 'stack' }, card('نصب بدون اینترنت', h('div', { class: 'stack' }, h('p', 'فایل TebYar.exe نسخه جدید را با فلش بیاورید و اینجا انتخاب کنید. فقط فایلی را نصب کنید که از سازنده برنامه گرفته‌اید.'), h('div', { class: 'toolbar' }, fromFile))), tokenCard())));
      draw();
    }

    // ---------- health ----------
    function healthTab() {
      const out = h('div', { class: 'stack' });
      const names = { books: ['حساب‌ها', 'سندها متوازن‌اند و موجودی کالا، صندوق، بانک و چک‌ها با دفتر حسابداری یکی است.'], file: ['فایل اطلاعات', 'فایل اطلاعات سالم است.'], links: ['ارتباط سندها', 'همه سندها به کالا، مشتری و حساب‌های خود وصل‌اند.'] };
      const run = button('بررسی دوباره', { icon: 'refresh', run: check });
      async function check() {
        out.replaceChildren(h('div', { class: 'loading' }, 'در حال بررسی اطلاعات…'));
        try {
          const r = await api.get('/api/data-health'), bad = Object.keys(names).filter(k => !r[k].ok);
          out.replaceChildren(
            h('p', { class: 'strong', style: { fontSize: '16px' } }, bad.length ? badge('مشکل پیدا شد', 'bad') : badge('همه چیز درست است', 'ok')),
            ...Object.entries(names).map(([k, [title, good]]) => line(r[k].ok ? 'ok' : 'bad', r[k].ok ? 'check' : 'alert', h('strong', title), ': ', r[k].ok ? good : r[k].message)),
            bad.length ? h('p', 'سند تازه‌ای ثبت نکنید. از برگه «پشتیبان‌گیری» آخرین نسخه سالم را بازیابی کنید یا متن بالا را برای پشتیبانی برنامه بفرستید.') : '',
            h('p', { class: 'hint' }, `زمان بررسی: ${fmt.dateTime(r.at)} · حجم فایل اطلاعات: ${size(r.size ?? 0)}`));
        } catch (e) { out.replaceChildren(line('bad', 'alert', e.message)); }
      }
      check();
      return card('سلامت اطلاعات', out, h('div', { style: { marginBlockStart: '14px' } }, run));
    }

    const log = () => {
      const t = dataTable({ title: 'سابقه پشتیبان‌گیری', rows: info.log, empty: 'هنوز پشتیبانی گرفته نشده است.', columns: [{ key: 'at', label: 'زمان', type: 'datetime' }, { key: 'kind', label: 'نوع', type: 'badge', tones: KINDS },
        { key: 'ok', label: 'نتیجه', render: r => r.ok ? badge('انجام شد', 'ok') : h('span', badge('انجام نشد', 'bad'), ' ', r.message) }, { key: 'path', label: 'فایل', render: r => path(r.path) }, { key: 'size', label: 'حجم', render: r => r.ok ? size(r.size) : '' }] });
      reloaders.push(() => t.setRows(info.log));
      return t;
    };

    el.append(pageHead('پشتیبان‌گیری و به‌روزرسانی', { sub: `نسخه برنامه: ${state.settings.app_version ?? ''}` }), tabs([
      { key: 'backup', label: 'پشتیبان‌گیری و بازیابی', render: backupTab }, { key: 'update', label: 'به‌روزرسانی', render: updateTab }, { key: 'health', label: 'سلامت اطلاعات', render: healthTab }, { key: 'log', label: 'سابقه', render: log },
    ], { value: query.tab ?? 'backup' }));
    return () => { alive = false; clearTimeout(timer); };
  },
};

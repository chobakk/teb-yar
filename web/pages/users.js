import { state, h, api, fmt, button, badge, modal, confirmBox, toast, tabs, pageHead, dataTable, form, checkbox, textInput, field, lookup, clearLookups, newRequestId } from '../ui.js';

/** Checkbox list usable as a form field: .value = chosen values. */
function checkList(options, value = []) {
  const boxes = options.map(o => checkbox(o.label, { checked: value.includes(o.value) }));
  const el = h('div', { class: 'cols', style: { '--min': '160px', gap: '0 12px' } }, boxes);
  Object.defineProperty(el, 'value', { get: () => options.filter((_, i) => boxes[i].checked).map(o => o.value), set: v => boxes.forEach((b, i) => { b.checked = v.includes(options[i].value); }) });
  return el;
}

const passwordCheck = v => v.length < 6 ? 'رمز عبور باید دست‌کم 6 نویسه باشد.' : null;
const device = r => (r.device ?? '').split(' / ')[0];

export default {
  title: 'کاربران و دسترسی‌ها',
  async render(el, { query }) {
    let users, roleTable, sessions, roles = [], permissions = [];
    const loadRoles = async () => ({ roles, permissions } = await api.get('/api/roles'));
    await loadRoles();

    // ---------- users ----------
    async function editUser(u) {
      const branches = await lookup('branches'), requestId = newRequestId();
      const f = form([
        { name: 'full_name', label: 'نام و نام خانوادگی', required: true, value: u?.full_name },
        { name: 'username', label: 'نام کاربری', required: true, value: u?.username, dir: 'ltr', autocapitalize: 'off', hint: 'برای ورود به برنامه، با حروف انگلیسی یا عدد' },
        { name: 'phone', label: 'تلفن', value: u?.phone, dir: 'ltr', inputmode: 'tel' },
        { name: 'branch_id', label: 'شعبه', type: 'select', options: branches, placeholder: 'همه شعبه‌ها', value: u?.branch_id, hint: 'کاربر یک شعبه، کارهای شعبه‌های دیگر را نمی‌بیند.' },
        !u && { name: 'password', label: 'رمز عبور اول', type: 'password', required: true, dir: 'ltr', validate: passwordCheck, hint: 'کاربر در اولین ورود، رمز خودش را می‌گذارد.' },
        !u && { name: 'repeat', label: 'تکرار رمز عبور', type: 'password', required: true, dir: 'ltr', validate: (v, all) => v !== all.password ? 'با رمز عبور یکی نیست.' : null },
        { name: 'role_ids', label: 'نقش', type: 'custom', required: true, span: 'full', input: checkList(roles.map(r => ({ value: r.id, label: r.name })), u?.roles.map(r => r.id)), validate: v => v.length ? null : 'دست‌کم یک نقش انتخاب کنید.' },
      ]);
      modal({ title: u ? `ویرایش ${u.full_name}` : 'کاربر جدید', width: 620, body: f, actions: [{ label: 'ذخیره', primary: true, run: async close => {
        if (!f.validate()) return;
        const { repeat, ...v } = f.values();
        if (u) await api.put(`/api/users/${u.id}`, { ...v, active: !!u.active }, { requestId }); else await api.post('/api/users', v, { requestId });
        close(); saved('کاربر ذخیره شد.');
      } }, { label: 'انصراف' }] });
    }
    const saved = async text => {
      toast(text); clearLookups('users');
      await Promise.all([loadRoles(), users.reload({ keepPage: true }), sessions?.reload()]);
      roleTable?.setRows(roles);
    };
    async function setActive(u, active) {
      if (!await confirmBox(active ? `«${u.full_name}» دوباره بتواند وارد برنامه شود؟` : `«${u.full_name}» دیگر نمی‌تواند وارد برنامه شود و اگر الان وارد است، بیرون می‌رود. سندهایی که ثبت کرده سر جای خود می‌مانند.`, { danger: !active, okLabel: active ? 'فعال شود' : 'غیرفعال شود' })) return;
      await api.put(`/api/users/${u.id}`, { username: u.username, full_name: u.full_name, phone: u.phone, branch_id: u.branch_id, role_ids: u.roles.map(r => r.id), active });
      saved(active ? 'کاربر فعال شد.' : 'کاربر غیرفعال شد.');
    }
    function resetPassword(u) {
      const f = form([
        { name: 'password', label: 'رمز جدید', type: 'password', required: true, dir: 'ltr', validate: passwordCheck },
        { name: 'repeat', label: 'تکرار رمز جدید', type: 'password', required: true, dir: 'ltr', validate: (v, all) => v !== all.password ? 'با رمز جدید یکی نیست.' : null },
      ], { columns: 1 });
      modal({ title: `رمز جدید برای ${u.full_name}`, width: 400, body: [h('p', 'رمز را به کاربر بگویید. در ورود بعدی باید رمز خودش را بگذارد.'), f], actions: [{ label: 'ذخیره رمز', primary: true, run: async close => {
        if (!f.validate()) return;
        await api.post(`/api/users/${u.id}/password`, { password: f.values().password });
        close(); saved('رمز عبور عوض شد.');
      } }, { label: 'انصراف' }] });
    }
    const usersTab = () => users = dataTable({
      title: 'کاربران', load: () => api.get('/api/users'), onrow: editUser, empty: 'کاربری ثبت نشده است.', rowClass: u => u.active ? '' : 'muted',
      toolbar: [button('کاربر جدید', { primary: true, icon: 'plus', onclick: () => editUser() })],
      columns: [
        { key: 'full_name', label: 'نام' }, { key: 'username', label: 'نام کاربری', render: u => h('span', { class: 'ltr' }, u.username) },
        { key: 'roles', label: 'نقش', render: u => u.roles.map(r => r.name).join('، '), sortable: false },
        { key: 'branch_name', label: 'شعبه', render: u => u.branch_name || 'همه شعبه‌ها' },
        { key: 'last_login_at', label: 'آخرین ورود', type: 'datetime', render: u => fmt.dateTime(u.last_login_at) || 'هنوز وارد نشده' },
        { key: 'active', label: 'وضعیت', type: 'badge', render: u => !u.active ? badge('غیرفعال') : u.locked ? badge('قفل موقت', 'warn') : u.sessions ? badge('وارد شده', 'info') : badge('فعال', 'ok') },
      ],
      actions: [
        { label: 'ویرایش', icon: 'edit', run: editUser },
        { label: 'رمز جدید', icon: 'lock', show: u => u.id !== state.user.id && u.active, run: resetPassword },
        { label: 'غیرفعال کردن', icon: 'ban', danger: true, show: u => u.id !== state.user.id && u.active, run: u => setActive(u, false) },
        { label: 'فعال کردن', icon: 'check', show: u => !u.active, run: u => setActive(u, true) },
      ],
    });

    // ---------- roles ----------
    function editRole(role, copy) {
      const requestId = newRequestId(), fixed = role?.key === 'admin' && !copy;
      const sections = new Map();
      for (const p of permissions) sections.has(p.section) ? sections.get(p.section).push(p) : sections.set(p.section, [p]);
      const name = textInput({ value: !role ? '' : copy ? `${role.name} (نسخه)` : role.name, disabled: fixed }), nameField = field('نام نقش', name, { required: true });
      const boxes = new Map();
      const groups = [...sections].map(([title, list]) => {
        const items = list.map(p => { const b = checkbox(p.title, { checked: !!role?.permissions.includes(p.key), disabled: fixed }); boxes.set(p.key, b); return b; });
        const all = checkbox(title, { disabled: fixed });
        all.style.fontWeight = 700;
        const sync = () => { const n = items.filter(b => b.checked).length; all.checked = n === items.length; all.control.indeterminate = n > 0 && n < items.length; };
        all.addEventListener('change', () => items.forEach(b => { b.checked = all.checked; }));
        const box = h('section', { class: 'card', role: 'group', 'aria-label': title }, all, h('div', { style: { display: 'grid', paddingInlineStart: '14px' } }, items));
        box.addEventListener('change', e => { if (e.target !== all.control) sync(); });
        sync();
        return box;
      });
      modal({
        title: fixed ? 'نقش مدیر سیستم' : role && !copy ? `ویرایش نقش ${role.name}` : 'نقش جدید', width: 940,
        body: h('div', { class: 'form stack', style: { '--cols': 1 } }, fixed && h('p', { class: 'hint' }, 'مدیر سیستم همیشه همه دسترسی‌ها را دارد. برای ساختن نقشی شبیه آن، «کپی» را بزنید.'), nameField, h('div', { class: 'cols', style: { '--min': '260px' } }, groups)),
        actions: fixed ? [{ label: 'بستن' }] : [{ label: 'ذخیره', primary: true, run: async close => {
          if (!name.value.trim()) { nameField.error('نام نقش را بنویسید.'); name.focus(); return; }
          const body = { name: name.value, permissions: [...boxes].filter(([, b]) => b.checked).map(([k]) => k) };
          if (role && !copy) await api.put(`/api/roles/${role.id}`, body, { requestId }); else await api.post('/api/roles', body, { requestId });
          close(); saved('نقش ذخیره شد.');
        } }, { label: 'انصراف' }],
      });
    }
    const rolesTab = () => roleTable = dataTable({
      title: 'نقش‌ها', rows: roles, onrow: r => editRole(r),
      toolbar: [button('نقش جدید', { primary: true, icon: 'plus', onclick: () => editRole() })],
      columns: [{ key: 'name', label: 'نام نقش' }, { key: 'users', label: 'تعداد کاربر', type: 'num' },
        { key: 'count', label: 'دسترسی‌ها', render: r => r.permissions.length === permissions.length ? 'همه' : `${r.permissions.length} از ${permissions.length}`, sortable: false },
        { key: 'is_system', label: 'نوع', type: 'badge', tones: { 1: ['اصلی', 'info'], 0: ['ساخته شما', 'muted'] } }],
      actions: [{ label: 'ویرایش', icon: 'edit', show: r => r.key !== 'admin', run: r => editRole(r) }, { label: 'کپی', icon: 'copy', run: r => editRole(r, true) },
        { label: 'حذف', icon: 'trash', danger: true, show: r => !r.is_system, run: async r => {
          if (!await confirmBox(`نقش «${r.name}» حذف شود؟`, { danger: true, okLabel: 'حذف' })) return;
          await api.del(`/api/roles/${r.id}`); saved('نقش حذف شد.');
        } }],
    });

    // ---------- sessions ----------
    const sessionsTab = () => sessions = dataTable({
      title: 'ورودهای فعال', load: () => api.get('/api/sessions'),
      columns: [{ key: 'full_name', label: 'کاربر' }, { key: 'created_at', label: 'زمان ورود', type: 'datetime' }, { key: 'last_seen', label: 'آخرین کار', type: 'datetime' },
        { key: 'device', label: 'رایانه', render: r => h('span', { class: 'ltr', title: r.device }, [device(r), r.ip].filter(Boolean).join(' · ')) },
        { key: 'current', label: '', render: r => r.current ? badge('همین ورود شما', 'info') : null, sortable: false }],
      actions: [{ label: 'بیرون کردن', icon: 'logout', danger: true, show: r => !r.current, run: async r => {
        if (!await confirmBox(`«${r.full_name}» از برنامه بیرون برود؟ اگر کاری نیمه‌تمام داشته باشد، بعد از ورود دوباره می‌تواند ادامه دهد.`, { danger: true, okLabel: 'بیرون برود' })) return;
        await api.del(`/api/sessions/${r.id}`); toast('ورود کاربر بسته شد.'); sessions.reload(); users.reload({ keepPage: true });
      } }],
    });

    // ---------- keys of other programs ----------
    let keys;
    async function newKey() {
      const list = await api.get('/api/users'), requestId = newRequestId();
      const f = form([
        { name: 'name', label: 'نام کلید', required: true, hint: 'نام نرم‌افزاری که از کلید استفاده می‌کند؛ در تاریخچه دیده می‌شود.' },
        { name: 'user_id', label: 'با دسترسی کدام کاربر', type: 'select', required: true, placeholder: 'انتخاب کنید', options: list.filter(u => u.active).map(u => ({ value: u.id, label: u.full_name })), hint: 'بهتر است برای نرم‌افزار یک کاربر جدا با کمترین دسترسی لازم بسازید.' },
      ], { columns: 1 });
      modal({ title: 'کلید جدید', width: 440, body: f, actions: [{ label: 'ساخت کلید', primary: true, run: async close => {
        if (!f.validate()) return;
        const { key } = await api.post('/api/api-keys', f.values(), { requestId });
        close(); keys.reload(); showKey(key);
      } }, { label: 'انصراف' }] });
    }
    function showKey(key) {
      const input = textInput({ value: key, readonly: true, dir: 'ltr', onfocus: () => input.select() });
      modal({ title: 'کلید ساخته شد', width: 560, body: h('div', { class: 'stack' }, h('p', 'این کلید فقط همین یک بار نشان داده می‌شود. آن را کپی کنید و در نرم‌افزار دیگر بگذارید. هر کس کلید را داشته باشد، می‌تواند با دسترسی همان کاربر کار کند.'), field('کلید', input)),
        actions: [{ label: 'کپی کلید', primary: true, run: async () => { await navigator.clipboard.writeText(key); toast('کلید کپی شد.'); } }, { label: 'بستن' }] });
    }
    const keysTab = () => h('div', { class: 'stack' }, h('p', { class: 'hint' }, 'نرم‌افزار دیگری روی همین رایانه (مثلاً برنامه سایت یا حسابداری) با این کلید به طب یار وصل می‌شود و نام کاربری و رمز نمی‌خواهد. کلید نمی‌تواند کاربر، نقش، رمز، پشتیبان یا نسخه برنامه را عوض کند.'),
      keys = dataTable({
        title: 'کلیدهای اتصال', load: () => api.get('/api/api-keys'), empty: 'کلیدی ساخته نشده است.', toolbar: [button('کلید جدید', { primary: true, icon: 'plus', run: newKey })],
        columns: [{ key: 'name', label: 'نام کلید' }, { key: 'full_name', label: 'کاربر', render: k => [k.full_name, !k.user_active && [' ', badge('کاربر غیرفعال', 'warn')]] }, { key: 'created_at', label: 'زمان ساخت', type: 'datetime' },
          { key: 'last_used_at', label: 'آخرین استفاده', type: 'datetime', render: k => fmt.dateTime(k.last_used_at) || 'هنوز استفاده نشده' }],
        actions: [{ label: 'حذف کلید', icon: 'trash', danger: true, run: async k => {
          if (!await confirmBox(`کلید «${k.name}» حذف شود؟ نرم‌افزاری که از آن استفاده می‌کند همان لحظه قطع می‌شود.`, { danger: true, okLabel: 'حذف کلید' })) return;
          await api.del(`/api/api-keys/${k.id}`); toast('کلید حذف شد.'); keys.reload();
        } }],
      }));

    el.append(pageHead('کاربران و دسترسی‌ها', { sub: 'هر نفر با نام خودش وارد شود تا معلوم باشد هر کار را چه کسی انجام داده است.' }),
      tabs([{ key: 'users', label: 'کاربران', render: usersTab }, { key: 'roles', label: 'نقش‌ها', render: rolesTab }, { key: 'sessions', label: 'ورودهای فعال', render: sessionsTab }, { key: 'keys', label: 'کلیدهای اتصال', render: keysTab }], { value: query.tab ?? 'users' }));
  },
};

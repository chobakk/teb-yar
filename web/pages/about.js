// About: what this program is, its version, and updates from GitHub.
import { PRIVACY, askFeedback, developer } from '../developer.js';
import { state, can, h, button, card, pageHead } from '../ui.js';
import { updateCard } from './update-card.js';

export default {
  title: 'درباره برنامه',
  async render(el) {
    const s = state.settings;
    const intro = card(null, h('div', { class: 'stack', style: { justifyItems: 'center', textAlign: 'center' } },
      h('img', { src: '/img/logo.jpg', alt: '', style: { width: '150px', borderRadius: '12px' } }),
      h('div', h('h2', 'طب یار'), h('p', 'همیار همیشگی شما')),
      h('p', { class: 'strong' }, 'نسخه ', h('span', { class: 'ltr' }, s.app_version)),
      h('p', 'برنامه فروش، انبار و حسابداری فروشگاه تجهیزات پزشکی. همه اطلاعات در یک فایل روی همین رایانه است و برنامه بدون اینترنت هم کار می‌کند.'),
      h('div', { class: 'toolbar', style: { justifyContent: 'center' } }, h('a', { class: 'btn', href: '#/help' }, 'راهنما'),
        h('a', { class: 'btn', href: `https://github.com/${s.update_repo}/releases`, target: '_blank', rel: 'noopener' }, 'نسخه‌ها در GitHub'),
        developer().enabled && button('ارسال بازخورد', { onclick: askFeedback })),
      h('p', { class: 'hint' }, PRIVACY),
      h('p', { class: 'hint' }, 'قلم: وزیرمتن (', h('a', { href: '/fonts/OFL.txt', target: '_blank' }, 'مجوز OFL'), ')')));
    el.append(pageHead('درباره برنامه'), h('div', { class: 'cols', style: { '--min': '320px' } }, intro,
      can('backup.manage') ? await updateCard() : card('به‌روزرسانی', h('p', 'نسخه جدید را مدیر برنامه نصب می‌کند.'))));
  },
};

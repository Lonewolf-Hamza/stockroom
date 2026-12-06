import { h, icon, field, toast } from '../ui.js';
import { api, download } from '../api.js';
import { state, isOwner, loadMe } from '../app.js';

export async function render(page) {
  const s = await api.get('/api/settings');
  page.append(h('div', { class: 'page-head' }, h('h1', null, 'Settings')));

  if (isOwner()) {
    const company = h('input', { value: s.company, required: true });
    const currency = h('input', { value: s.currency, maxlength: 3, style: 'text-transform:uppercase' });
    const neg = h('input', { type: 'checkbox', checked: s.allow_negative });
    page.append(h('form', { class: 'card form', onsubmit: async (e) => {
      e.preventDefault();
      try {
        await api.put('/api/settings', { company: company.value, currency: currency.value, allow_negative: neg.checked });
        await loadMe();
        document.querySelector('.brand-co').textContent = state.company;
        toast('Settings saved.');
      } catch (ex) { toast(ex.message, 'error'); }
    } },
    h('h2', null, 'Business'),
    h('div', { class: 'grid2' }, field('Business name', company), field('Currency', currency, '3-letter code, e.g. USD, PKR, EUR, AED')),
    h('label', { class: 'check' }, neg, ' Allow stock to go below zero (for businesses that sell before stock is booked in)'),
    h('div', { class: 'form-foot' }, h('button', { class: 'btn primary', type: 'submit' }, 'Save'))));

    page.append(h('div', { class: 'card' },
      h('h2', null, 'Backup'),
      h('p', { class: 'muted' }, 'Download a complete copy of everything: items, stock, history, people. Keep it somewhere safe, like a USB drive or cloud storage.'),
      h('button', { class: 'btn', onclick: () => download('/api/backup').catch((e) => toast(e.message, 'error')) }, icon('download'), 'Download backup')));
  }

  const cur = h('input', { type: 'password', required: true, autocomplete: 'current-password' });
  const pw = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const pw2 = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  page.append(h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    if (pw.value !== pw2.value) return toast("The two new passwords don't match.", 'error');
    try {
      await api.post('/api/me/password', { current: cur.value, new: pw.value });
      e.target.reset();
      toast('Password changed. Other devices have been signed out.');
    } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Your password'),
  h('div', { class: 'grid3' }, field('Current password', cur), field('New password', pw, 'At least 8 characters.'), field('Repeat new password', pw2)),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn primary', type: 'submit' }, 'Change password'))));

  page.append(h('div', { class: 'card' },
    h('h2', null, 'Connecting other computers and phones'),
    h('p', null, 'Anyone on the same network can open Stockroom in their browser at:'),
    h('div', { class: 'creds mono' }, location.origin.includes('localhost') || location.origin.includes('127.0.0.1')
      ? 'This computer\'s network address (shown in the Stockroom window when it starts), e.g. http://192.168.1.20:8080'
      : location.origin),
    h('p', { class: 'muted small' }, 'They sign in with the username and password you give them on the Team page.'),
    h('p', { class: 'muted small' }, `Stockroom ${state.version}`)));
}

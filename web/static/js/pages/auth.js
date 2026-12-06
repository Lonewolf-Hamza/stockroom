import { h, clear, icon, field } from '../ui.js';
import { api } from '../api.js';
import { enterApp, state } from '../app.js';

function card(root, title, sub, form) {
  clear(root).appendChild(h('div', { class: 'auth' },
    h('div', { class: 'auth-card' },
      h('div', { class: 'auth-brand' }, h('div', { class: 'logo' }, icon('box', 22)), h('span', null, 'Stockroom')),
      h('h1', null, title),
      sub ? h('p', { class: 'muted' }, sub) : null,
      form)));
}

function errorBox() { return h('div', { class: 'notice error', hidden: true, role: 'alert' }); }
function showErr(box, msg) { box.hidden = false; clear(box).append(icon('alert'), h('span', null, msg)); }

export function renderLogin(root, status) {
  const user = h('input', { autocomplete: 'username', autofocus: true, required: true, autocapitalize: 'none' });
  const pass = h('input', { type: 'password', autocomplete: 'current-password', required: true });
  const err = errorBox();
  const btn = h('button', { class: 'btn primary block', type: 'submit' }, 'Sign in');
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault();
    btn.disabled = true;
    try {
      await api.post('/api/login', { username: user.value, password: pass.value });
      const next = new URLSearchParams(location.search).get('next');
      await enterApp(next && next.startsWith('/') && !next.startsWith('//') ? next : '/');
    } catch (ex) { showErr(err, ex.message); btn.disabled = false; pass.select(); }
  } }, err, field('Username', user), field('Password', pass), btn,
  h('p', { class: 'small center' }, h('a', { href: '#', onclick: (e) => { e.preventDefault(); renderForgot(root, status, user.value); } }, 'Forgot your password?')));
  card(root, status.site_name && status.site_name !== 'Stockroom' ? `Sign in to ${status.site_name}` : 'Sign in to Stockroom', null, form);
}

// Forgot password: answer your security questions, then choose a new password.
function renderForgot(root, status, username = '') {
  const back = () => h('p', { class: 'small center' }, h('a', { href: '#', onclick: (e) => { e.preventDefault(); renderLogin(root, status); } }, 'Back to sign in'));
  const user = h('input', { value: username, autocomplete: 'username', autofocus: true, required: true, autocapitalize: 'none' });
  const err = errorBox();
  const btn = h('button', { class: 'btn primary block', type: 'submit' }, 'Next');
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault();
    btn.disabled = true;
    try {
      const r = await api.post('/api/recover/questions', { username: user.value });
      renderAnswers(root, status, user.value, r.questions, back);
    } catch (ex) { showErr(err, ex.message); btn.disabled = false; }
  } }, err, field('Username', user), btn, back());
  card(root, 'Reset your password', 'Answer the security questions you chose under My password, then pick a new password. No security questions? Ask the Admin or your project manager to set a new password.', form);
  user.focus();
}

function renderAnswers(root, status, username, questions, back) {
  const answers = questions.map(() => h('input', { required: true, autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false' }));
  const pass = h('input', { type: 'password', required: true, minlength: 8, autocomplete: 'new-password' });
  const pass2 = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const err = errorBox();
  const btn = h('button', { class: 'btn primary block', type: 'submit' }, 'Set new password and sign in');
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault();
    if (pass.value !== pass2.value) return showErr(err, "The two passwords don't match.");
    btn.disabled = true;
    try {
      await api.post('/api/recover', { username, answers: answers.map((a) => a.value), password: pass.value });
      history.replaceState(null, '', '/');
      await enterApp('/');
    } catch (ex) { showErr(err, ex.message); btn.disabled = false; }
  } }, err,
  questions.map((q, i) => field(q, answers[i])),
  h('p', { class: 'muted small' }, 'Capital letters and extra spaces in answers don\'t matter.'),
  h('div', { class: 'grid2' }, field('New password', pass, 'At least 8 characters.'), field('Repeat new password', pass2)),
  btn, back());
  card(root, 'Answer your security questions', `For ${username}`, form);
  answers[0]?.focus();
}

export function renderSetup(root, token, status) {
  if (!token) {
    card(root, 'Finish setting up Stockroom', null, h('div', null,
      h('p', null, 'To create the Admin account, open the setup link that Stockroom showed when it started.'),
      h('p', { class: 'muted' }, 'It looks like http://localhost:8080/setup?token=… and is printed in the Stockroom window (or the server log).')));
    return;
  }
  const company = h('input', { placeholder: 'e.g. Rahman Traders', autofocus: true });
  const name = h('input', { required: true, autocomplete: 'name' });
  const user = h('input', { required: true, autocomplete: 'username', autocapitalize: 'none' });
  const pass = h('input', { type: 'password', required: true, minlength: 8, autocomplete: 'new-password' });
  const pass2 = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const currency = h('input', { value: guessCurrency(), maxlength: 3, style: 'text-transform:uppercase' });
  const err = errorBox();
  const btn = h('button', { class: 'btn primary block', type: 'submit' }, 'Create Admin account');
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault();
    if (pass.value !== pass2.value) return showErr(err, "The two passwords don't match.");
    btn.disabled = true;
    try {
      await api.post('/api/setup', { token, company: company.value, name: name.value, username: user.value, password: pass.value, currency: currency.value });
      history.replaceState(null, '', '/');
      await enterApp('/');
    } catch (ex) { showErr(err, ex.message); btn.disabled = false; }
  } }, err,
  field('First project name', company, 'Your business, department or site. You can add more projects later.'),
  h('div', { class: 'grid2' }, field('Your name', name), field('Currency', currency, '3-letter code, e.g. USD, PKR, AED')),
  field('Username', user, 'You sign in with this.'),
  h('div', { class: 'grid2' }, field('Password', pass, 'At least 8 characters.'), field('Repeat password', pass2)),
  btn);
  card(root, 'Welcome to Stockroom', 'You are creating the Admin account. The Admin creates projects, sees everything, and decides who else can use Stockroom.', form);
}

function guessCurrency() {
  try {
    const loc = navigator.language || 'en-US';
    const region = loc.split('-')[1];
    const map = { US: 'USD', GB: 'GBP', PK: 'PKR', IN: 'INR', AE: 'AED', SA: 'SAR', CA: 'CAD', AU: 'AUD', DE: 'EUR', FR: 'EUR', ES: 'EUR', IT: 'EUR', NL: 'EUR' };
    return map[region] || 'USD';
  } catch { return 'USD'; }
}

export function renderForcePassword(root) {
  const cur = h('input', { type: 'password', required: true, autocomplete: 'current-password', autofocus: true });
  const pass = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const pass2 = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const err = errorBox();
  const btn = h('button', { class: 'btn primary block', type: 'submit' }, 'Save new password');
  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault();
    if (pass.value !== pass2.value) return showErr(err, "The two passwords don't match.");
    btn.disabled = true;
    try {
      await api.post('/api/me/password', { current: cur.value, new: pass.value });
      await enterApp(location.pathname);
    } catch (ex) { showErr(err, ex.message); btn.disabled = false; }
  } }, err, field('Temporary password you were given', cur), field('New password', pass, 'At least 8 characters. Only you will know it.'), field('Repeat new password', pass2), btn);
  card(root, `Hi ${state.me.name}, choose your own password`, 'You were given a temporary password. Pick your own before you start.', form);
}

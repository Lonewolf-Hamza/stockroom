import { h, icon, field, samePasswords, toast, confirmDialog } from '../ui.js';
import { api } from '../api.js';
import { state, isFull, isAdmin, reloadProject, refreshProjects, bumpLogo, logoEl, go, P, L, KINDS, KIND_HELP } from '../app.js';

// Each card saves on its own, and the page is drawn again after. What was typed in the other cards is put back.
const inputsOf = (page) => [...page.querySelectorAll('form input:not([type=file]), form textarea')];
const valueOf = (x) => (x.type === 'checkbox' ? x.checked : x.value);
let drawn = [], kept = null;
function redraw(page) {
  const now = inputsOf(page).map(valueOf);
  kept = { pid: state.pid, edits: now.map((v, i) => (v === drawn[i] ? null : v)) };
  go(L('/settings'), { replace: true });
}
function putBack(page) {
  const inputs = inputsOf(page);
  drawn = inputs.map(valueOf);
  if (kept?.pid === state.pid) inputs.forEach((x, i) => {
    const v = kept.edits[i];
    if (v != null) x[x.type === 'checkbox' ? 'checked' : 'value'] = v;
  });
  kept = null;
}

// Project settings: name, logo, invoice details. For the project's manager and the Admin.
export async function render(page) {
  if (!isFull()) throw new Error('Only the project manager or the Admin can change project settings.');
  const { project: p } = await api.get(P('/project'));
  const inp = (v, attrs = {}) => h('input', { value: v ?? '', ...attrs });
  const name = inp(p.name, { required: true });
  const currency = inp(p.currency, { maxlength: 3, style: 'text-transform:uppercase' });
  const neg = h('input', { type: 'checkbox', checked: p.allow_negative });
  const address = h('textarea', { rows: 3 }, p.address);
  const phone = inp(p.phone), email = inp(p.email, { type: 'email' }), taxId = inp(p.tax_id);
  const taxRate = inp(p.tax_rate || '', { type: 'number', min: 0, max: 100, step: 'any', placeholder: '0' });
  const footer = h('textarea', { rows: 2, placeholder: 'e.g. Thank you for your business. Payment due within 30 days.' }, p.invoice_footer);

  const save = async (extra = {}) => {
    await api.put(P('/project'), { name: name.value, currency: currency.value, allow_negative: neg.checked, address: address.value, phone: phone.value,
      email: email.value, tax_id: taxId.value, tax_rate: Number(taxRate.value || 0), invoice_footer: footer.value, archived: p.archived, ...extra });
  };

  const logoBox = h('div', { class: 'logo-edit' });
  const drawLogo = () => {
    logoBox.replaceChildren(logoEl(state.project, 64),
      h('div', null,
        h('label', { class: 'btn small' }, icon('image', 14), state.project.has_logo ? 'Change logo' : 'Upload logo',
          h('input', { type: 'file', accept: 'image/png,image/jpeg,image/gif,image/webp', hidden: true, onchange: async (e) => {
            const f = e.target.files[0];
            if (!f) return;
            const fd = new FormData(); fd.append('logo', f);
            try { await api.upload(P('/logo'), fd); bumpLogo(); await reloadProject(); toast('Logo updated.'); redraw(page); } catch (ex) { toast(ex.message, 'error'); }
          } })),
        state.project.has_logo ? h('button', { class: 'btn ghost small', onclick: async () => {
          try { await api.del(P('/logo')); bumpLogo(); await reloadProject(); toast('Logo removed.'); redraw(page); } catch (ex) { toast(ex.message, 'error'); }
        } }, 'Remove') : null,
        h('div', { class: 'hint' }, 'PNG or JPG under 1 MB. Shown in the menu and on invoices.')));
  };
  drawLogo();

  page.append(h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'Project settings'), h('p', { class: 'muted' }, p.name))));
  page.append(h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    try { await save(); await reloadProject(); await refreshProjects(); toast('Settings saved.'); redraw(page); } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Project'),
  logoBox,
  h('div', { class: 'grid2' }, field('Project name', name), field('Currency', currency, '3-letter code, e.g. PKR, USD, EUR, AED')),
  h('label', { class: 'check' }, neg, ' Allow stock to go below zero (for businesses that sell before stock is booked in)'),
  h('h2', null, 'On invoices and bills'),
  h('div', { class: 'grid2' }, field('Address', address), h('div', null, field('Phone', phone), field('Email', email))),
  h('div', { class: 'grid2' }, field('Tax / registration number', taxId), field('Default tax rate (%)', taxRate)),
  field('Note at the bottom of invoices', footer),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn primary', type: 'submit' }, 'Save'))));

  page.append(featuresCard(page, save, p), kindsCard(page, save, p));

  if (isAdmin()) {
    page.append(h('div', { class: 'card danger-zone' },
      h('h2', null, p.archived ? 'Restore this project' : 'Archive this project'),
      h('p', { class: 'muted' }, p.archived ? 'Bring it back so its team can use it again.' : 'Hides the project from everyone except you. Nothing is deleted, and you can restore it later.'),
      h('button', { class: 'btn ' + (p.archived ? 'primary' : 'danger'), onclick: async () => {
        if (!p.archived && !(await confirmDialog('Archive this project?', `${p.name} will be hidden from its team until you restore it.`, { ok: 'Archive', danger: true }))) return;
        try { await save({ archived: !p.archived }); await refreshProjects(); toast(p.archived ? 'Project restored.' : 'Project archived.'); go('/projects'); } catch (ex) { toast(ex.message, 'error'); }
      } }, p.archived ? 'Restore project' : 'Archive project')));
  }
  putBack(page);
}

// Features: switch off what this project doesn't use. It disappears for everyone in the project.
function featuresCard(page, save, p) {
  const defs = state.projectFeatures || [];
  const boxes = defs.map((f) => ({ key: f.key, box: h('input', { type: 'checkbox', checked: !p.features_off.includes(f.key) }), f }));
  return h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    const off = boxes.filter((b) => !b.box.checked).map((b) => b.key);
    try {
      await save({ features_off: off });
      await reloadProject();
      toast('Features saved.');
      redraw(page);
    } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Features'),
  h('p', { class: 'muted' }, 'Untick what this project doesn\'t use. It disappears from the menu for everyone in the project, you included. Nothing is deleted: tick it again to bring it all back.'),
  boxes.map(({ box, f }) => h('label', { class: 'check feature' }, box, h('span', null, h('span', { class: 'strong' }, f.label), h('span', { class: 'muted small block' }, f.help)))),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn', type: 'submit' }, 'Save features')));
}

// Kinds of item: the project's own names for assets, stock and accessories.
function kindsCard(page, save, p) {
  const inputs = KINDS.map((k) => h('input', { value: p.kind_labels[k], maxlength: 30, required: true, 'aria-label': 'Name for ' + k }));
  return h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    const labels = {};
    KINDS.forEach((k, i) => { labels[k] = inputs[i].value; });
    try {
      await save({ kind_labels: labels });
      await reloadProject();
      toast('Names saved.');
      redraw(page);
    } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Kinds of item'),
  h('p', { class: 'muted' }, 'Every category is one of three kinds. Call them what your team calls them.'),
  h('div', { class: 'grid3' }, KINDS.map((k, i) => field(defaultKind(k), inputs[i], KIND_HELP[k]))),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn', type: 'submit' }, 'Save names')));
}

function defaultKind(k) {
  return { asset: 'One by one (assets)', stock: 'Counted, kept (stock / spares)', consumable: 'Counted, used up (accessories)' }[k];
}

// My account: change password, and how others connect.
export async function renderAccount(page) {
  const cur = h('input', { type: 'password', required: true, autocomplete: 'current-password' });
  const pw = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const pw2 = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const match = samePasswords(pw, pw2);
  page.append(h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'My account'), h('p', { class: 'muted' }, state.me.name + ' · ' + state.me.username))));
  page.append(h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    if (!match()) return;
    try {
      await api.post('/api/me/password', { current: cur.value, new: pw.value });
      e.target.reset();
      toast('Password changed. Other devices have been signed out.');
    } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Change your password'),
  h('div', { class: 'grid3' }, field('Current password', cur), field('New password', pw, 'At least 8 characters.'), field('Repeat new password', pw2)),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn primary', type: 'submit' }, 'Change password'))));

  page.append(await securityQuestionsCard());

  page.append(h('div', { class: 'card' },
    h('h2', null, 'Connecting other computers and phones'),
    h('p', null, 'Anyone on the same network can open Stockroom in their browser at:'),
    h('div', { class: 'creds mono' }, location.hostname === 'localhost' || location.hostname === '127.0.0.1'
      ? 'This computer\'s network address (shown in the Stockroom window when it starts), e.g. http://192.168.1.20:8080'
      : location.origin),
    h('p', null, 'On Android phones, use the app: see ', h('a', { href: '/phone', 'data-link': true }, 'Phone app'), '.'),
    h('p', { class: 'muted small' }, `Stockroom ${state.version}`)));
}

const SUGGESTED_QUESTIONS = [
  'What was the name of your first pet?',
  'What was the name of your first school?',
  'What is the first name of your best childhood friend?',
  'What was your childhood nickname?',
  'What street did you live on as a child?',
  'What was the make of your first car or motorbike?',
  'What was your first job?',
  "What is your oldest cousin's first name?",
];
const OWN = '__own__';

// Security questions: lets this person reset a forgotten password from the sign-in page.
async function securityQuestionsCard() {
  const { questions: current } = await api.get('/api/me/security');
  const isSet = current.length === 3;
  const rows = [0, 1, 2].map((i) => {
    const pre = current[i] || SUGGESTED_QUESTIONS[i];
    const known = SUGGESTED_QUESTIONS.includes(pre);
    const own = h('input', { value: known ? '' : pre, placeholder: 'Type your own question', maxlength: 200, hidden: known });
    const sel = h('select', { onchange: () => { own.hidden = sel.value !== OWN; if (!own.hidden) own.focus(); } },
      SUGGESTED_QUESTIONS.map((q) => h('option', { value: q, selected: q === pre }, q)),
      h('option', { value: OWN, selected: !known }, 'Write my own question…'));
    const ans = h('input', { required: true, autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', maxlength: 200 });
    const q = () => (sel.value === OWN ? own.value : sel.value);
    return { q, ans, el: h('div', { class: 'grid2' }, h('div', { class: 'field' }, h('label', null, `Question ${i + 1}`), sel, own), field('Answer', ans)) };
  });
  const pw = h('input', { type: 'password', required: true, autocomplete: 'current-password' });
  const status = h('div', { class: 'notice ' + (isSet ? 'info' : 'warn') }, icon(isSet ? 'check' : 'alert'),
    h('span', null, isSet ? 'Your security questions are set. If you forget your password, use "Forgot your password?" on the sign-in page.'
      : "You haven't set security questions yet. Without them, only the Admin can reset your password if you forget it."));
  return h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    try {
      await api.put('/api/me/security', { password: pw.value, questions: rows.map((r) => ({ question: r.q(), answer: r.ans.value })) });
      state.securitySet = true;
      toast('Security questions saved.');
      go('/account', { replace: true });
    } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Security questions'),
  status,
  h('p', { class: 'muted' }, 'Pick answers only you know and will remember. Capital letters and extra spaces don\'t matter.' + (isSet ? ' Saving replaces your current questions and answers.' : '')),
  rows.map((r) => r.el),
  h('div', { class: 'grid3' }, field('Current password', pw, 'To confirm it\'s you.')),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn primary', type: 'submit' }, isSet ? 'Change security questions' : 'Save security questions')));
}

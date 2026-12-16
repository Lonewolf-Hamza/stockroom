// Team & access for one project. The project manager and the Admin decide who can do and see what.
import { h, clear, icon, field, toast, modal, fieldError, timeAgo, badge, confirmDialog } from '../ui.js';
import { api } from '../api.js';
import { state, isFull, isAdmin, P, on } from '../app.js';

const LEVELS = [['none', 'No'], ['request', 'Needs approval'], ['allow', 'Yes']];

export async function render(page) {
  if (!isFull()) throw new Error('Only the project manager or the Admin can manage the team.');
  const data = await api.get(P('/members'));
  const { members, perm_defs: defs, presets, hideable, custom_fields: customFields, can_set_managers: canSetManagers } = data;
  const locs = state.meta.all_locations;
  const cats = state.meta.categories;
  const redraw = async () => { clear(page); await render(page); };

  function summary(m) {
    if (m.role === 'manager') return 'Project manager: full control of this project, approves changes.';
    const yes = defs.filter((d) => m.perms[d.key] === 'allow').length;
    const ask = defs.filter((d) => m.perms[d.key] === 'request').length;
    const p = presets.find((x) => sameKeys(x.perms, m.perms));
    const limits = [];
    if (m.own_only) limits.push('only their own equipment');
    if (m.locations.length) limits.push(`${m.locations.length} place${m.locations.length > 1 ? 's' : ''}`);
    if (m.categories.length) limits.push(`${m.categories.length} categor${m.categories.length > 1 ? 'ies' : 'y'}`);
    if (m.hidden.length) limits.push(`${m.hidden.length} hidden field${m.hidden.length > 1 ? 's' : ''}`);
    return (p ? p.label + ': ' : '') + `${yes} allowed, ${ask} need approval` + (limits.length ? ' · sees ' + limits.join(', ') : '');
  }

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Team & access'),
        h('p', { class: 'muted' }, `Who works on ${state.project.name}, what they can do, and what they can see. Everything they do is logged in History.`)),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => edit(null) }, icon('plus'), 'Add person'))),
    h('div', { class: 'card flush' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, 'Person'), h('th', null, 'Access'), h('th', { class: 'hide-sm' }, 'Last signed in'), h('th'))),
      h('tbody', null,
        members.length === 0 ? h('tr', null, h('td', { colspan: 4, class: 'muted pad' }, 'No one else is in this project yet. The Admin always has access.')) : null,
        members.map((m) => h('tr', { class: m.active ? '' : 'dim' },
          h('td', null, h('div', { class: 'strong' }, m.name, ' ', m.role === 'manager' ? badge('Manager', 'blue') : null, !m.active ? badge('Switched off', 'gray') : null),
            h('div', { class: 'muted small' }, m.username)),
          h('td', { class: 'small' }, summary(m)),
          h('td', { class: 'hide-sm muted small' }, timeAgo(m.last_login)),
          h('td', { class: 'num' }, m.id === state.me.id && !isAdmin() ? null : h('button', { class: 'btn ghost small', onclick: () => edit(m) }, 'Edit'))))))),
  );

  function edit(m) {
    const isNew = !m;
    const perms = { ...(m?.perms || presets.find((p) => p.key === 'staff').perms) };
    let role = m?.role || 'member';
    const newAcct = h('input', { type: 'radio', name: 'acct', checked: true });
    const oldAcct = h('input', { type: 'radio', name: 'acct' });
    const name = h('input', { value: m?.name || '', autofocus: true });
    const username = h('input', { value: m?.username || '', disabled: !isNew, autocapitalize: 'none' });
    const password = h('input', { type: 'text', value: isNew ? suggestPassword() : '', class: 'mono' });
    const newOnly = h('div', { class: 'grid2' }, field('Name', name), field('Temporary password', password, "They'll choose their own the first time they sign in."));
    if (isNew) [newAcct, oldAcct].forEach((r) => r.addEventListener('change', () => { newOnly.hidden = oldAcct.checked; }));

    // Role
    const roleBox = h('div', { class: 'seg role-seg' });
    const drawRole = () => {
      clear(roleBox).append(...[['member', 'Member', 'You choose what they can do and see'], ['manager', 'Project manager', 'Runs this project: full access, manages its team, approves changes']]
        .map(([v, l, hint]) => h('button', { type: 'button', class: 'seg-btn' + (role === v ? ' on allow' : ''), title: hint, disabled: !canSetManagers,
          onclick: () => { role = v; drawRole(); memberPart.hidden = role === 'manager'; } }, l)));
    };
    drawRole();

    // Permissions
    const grid = h('div', { class: 'perm-grid' });
    const presetRow = h('div', { class: 'presets' });
    function drawGrid() {
      clear(grid);
      let group = '';
      for (const d of defs) {
        if (d.group !== group) { group = d.group; grid.append(h('div', { class: 'perm-group' }, group)); }
        const cur = perms[d.key] || 'none';
        const seg = h('div', { class: 'seg', role: 'radiogroup', 'aria-label': d.label },
          LEVELS.filter(([v]) => v !== 'request' || d.approvable).map(([v, l]) => h('button', {
            type: 'button', role: 'radio', 'aria-checked': cur === v ? 'true' : 'false', class: 'seg-btn ' + v + (cur === v ? ' on' : ''),
            'data-perm': d.key + ':' + v,
            onclick: () => { if (v === 'none') delete perms[d.key]; else perms[d.key] = v; drawGrid(); grid.querySelector(`[data-perm="${d.key}:${v}"]`)?.focus(); },
          }, l)));
        grid.append(h('div', { class: 'perm-row' }, h('div', null, h('div', { class: 'strong' }, d.label), h('div', { class: 'muted small' }, d.help)), seg));
      }
      clear(presetRow).append(h('span', { class: 'muted small' }, 'Start from:'), ...presets.map((p) =>
        h('button', { type: 'button', class: 'chip' + (sameKeys(p.perms, perms) ? ' on' : ''), title: p.help, onclick: () => { Object.keys(perms).forEach((k) => delete perms[k]); Object.assign(perms, p.perms); drawGrid(); } }, p.label)));
    }
    drawGrid();

    // What they see
    const checks = (items, chosen) => items.map((x) => { const c = h('input', { type: 'checkbox', value: x.id ?? x.key, checked: chosen.includes(x.id ?? x.key) }); return [c, h('label', { class: 'check' }, c, ' ', x.path || x.label || x.name)]; });
    const scope = (label, items, chosen) => {
      const all = h('input', { type: 'radio', name: label, checked: chosen.length === 0 });
      const some = h('input', { type: 'radio', name: label, checked: chosen.length > 0 });
      const cs = checks(items, chosen);
      const box = h('div', { class: 'loc-checks', hidden: !some.checked }, cs.map((x) => x[1]));
      [all, some].forEach((r) => r.addEventListener('change', () => { box.hidden = !some.checked; }));
      return { el: h('div', { class: 'scope', onchange: () => fieldError(some, '') }, h('label', { class: 'check' }, all, ` All ${label}`), h('label', { class: 'check' }, some, ' Only these:'), box),
        get: () => (some.checked ? cs.filter(([c]) => c.checked).map(([c]) => Number(c.value)) : []), some };
    };
    const locScope = scope('sites and departments', locs, m?.locations || []);
    const catScope = scope('categories', cats, m?.categories || []);
    const hidChecks = checks([...hideable, ...customFields], m?.hidden || []);
    const ownOnly = h('input', { type: 'checkbox', checked: m?.own_only });

    const memberPart = h('div', { hidden: role === 'manager' },
      h('h3', null, 'What can they do?'),
      h('p', { class: 'muted small' }, '“Needs approval” lets them make the change, but nothing happens until a manager approves it.'),
      presetRow, grid,
      h('h3', null, 'What can they see?'),
      h('div', { class: 'grid2 top' },
        on('locations') ? h('div', null, h('div', { class: 'strong small' }, 'Places'), locScope.el) : null,
        h('div', null, h('div', { class: 'strong small' }, 'Equipment types and categories'), catScope.el)),
      h('div', { class: 'strong small' }, 'Hide these details from them'),
      h('div', { class: 'loc-checks' }, hidChecks.map((x) => x[1])),
      h('label', { class: 'check' }, ownOnly, ' Only show equipment assigned to them (for staff who just need to see and report problems with their own devices)'));

    const active = h('input', { type: 'checkbox', checked: m ? m.active : true });
    modal({ title: isNew ? 'Add a person to ' + state.project.name : `${m.name}`, wide: true,
      // Role and permission buttons count as typing, so closing by accident asks first.
      body: h('div', { onclick: (e) => { if (e.target.closest('.seg-btn, .chip')) e.currentTarget.dispatchEvent(new Event('input', { bubbles: true })); } },
        isNew ? h('div', { class: 'acct-choice' }, h('label', { class: 'check' }, newAcct, ' New account'), h('label', { class: 'check' }, oldAcct, ' Someone who already has an account')) : null,
        h('div', { class: 'grid2' }, field('Username', username, isNew ? 'They sign in with this.' : null)),
        isNew ? newOnly : null,
        h('h3', null, 'Role'), roleBox,
        !canSetManagers ? h('p', { class: 'muted small' }, 'Only the Admin can make someone a project manager.') : null,
        memberPart,
        !isNew ? h('div', { class: 'danger-zone' },
          isAdmin() ? h('label', { class: 'check' }, active, ' Account switched on (untick to block them from signing in anywhere)') : null,
          h('div', { class: 'btn-row' },
            h('button', { type: 'button', class: 'btn small', onclick: () => setPassword(m) }, icon('lock', 14), 'Set a new password'),
            h('button', { type: 'button', class: 'btn small ghost danger-text', onclick: () => remove(m) }, icon('trash', 14), 'Remove from project'))) : null),
      actions: [{ label: 'Cancel' }, { label: isNew ? 'Add person' : 'Save', kind: 'primary', submit: true, onClick: async () => {
        const body = { role, perms, locations: locScope.get(), categories: catScope.get(), own_only: ownOnly.checked,
          hidden: hidChecks.filter(([c]) => c.checked).map(([c]) => c.value) };
        if (locScope.some.checked && !body.locations.length) { fieldError(locScope.some, 'Pick at least one place, or choose All.'); locScope.some.focus(); return false; }
        if (catScope.some.checked && !body.categories.length) { fieldError(catScope.some, 'Pick at least one category, or choose All.'); catScope.some.focus(); return false; }
        try {
          if (isNew) {
            Object.assign(body, { new: newAcct.checked, username: username.value, name: name.value, password: password.value });
            await api.post(P('/members'), body);
            if (newAcct.checked) showCredentials(body); else toast('Added to the project.');
          } else {
            await api.put(P(`/members/${m.id}`), body);
            if (isAdmin() && active.checked !== m.active) await api.put(`/api/users/${m.id}`, { active: active.checked });
            toast('Access updated.');
          }
          await redraw();
        } catch (e) { toast(e.message, 'error'); return false; }
      } }] });
  }

  async function remove(m) {
    if (!(await confirmDialog(`Remove ${m.name}?`, `${m.name} won't be able to open ${state.project.name} any more. Their account and history are kept.`, { ok: 'Remove', danger: true }))) return;
    try { await api.del(P(`/members/${m.id}`)); toast('Removed.'); document.querySelector('.overlay')?.remove(); await redraw(); } catch (e) { toast(e.message, 'error'); }
  }
}

export function showCredentials(b) {
  modal({ title: `${b.name} can now sign in`, body: h('div', null,
    h('p', null, 'Send them these details:'),
    h('div', { class: 'creds mono' }, h('div', null, 'Address: ', location.origin), h('div', null, 'Username: ', b.username), h('div', null, 'Password: ', b.password)),
    h('p', { class: 'muted small' }, "They'll be asked to choose their own password the first time.")),
  actions: [{ label: 'Copy', onClick: async () => {
    try {
      await navigator.clipboard.writeText(`Stockroom: ${location.origin}\nUsername: ${b.username}\nPassword: ${b.password}`);
      toast('Copied.');
    } catch { toast("Your browser didn't allow copying here. Select the details and copy them yourself.", 'error'); }
    return false;
  } }, { label: 'Done', kind: 'primary', submit: true }] });
}

export function setPassword(u) {
  const pw = h('input', { type: 'text', value: suggestPassword(), class: 'mono', required: true, autofocus: true });
  modal({ title: `New password for ${u.name}`,
    body: h('div', null, field('New password', pw, "They'll be signed out everywhere and asked to choose their own password next time.")),
    actions: [{ label: 'Cancel' }, { label: 'Set password', kind: 'primary', submit: true, onClick: async () => {
      try { await api.post(`/api/users/${u.id}/password`, { password: pw.value }); toast('Password changed.'); } catch (e) { toast(e.message, 'error'); return false; }
    } }] });
}

function sameKeys(a, b) {
  const ka = Object.keys(a).filter((k) => a[k] !== 'none'), kb = Object.keys(b).filter((k) => b[k] !== 'none');
  return ka.length === kb.length && ka.every((k) => a[k] === b[k]);
}

export function suggestPassword() {
  const words = ['amber', 'river', 'cedar', 'falcon', 'maple', 'harbor', 'copper', 'meadow', 'summit', 'lotus', 'orbit', 'pepper', 'stone', 'tiger', 'velvet'];
  const r = new Uint32Array(3);
  crypto.getRandomValues(r);
  return `${words[r[0] % words.length]}-${words[r[1] % words.length]}-${(r[2] % 900) + 100}`;
}

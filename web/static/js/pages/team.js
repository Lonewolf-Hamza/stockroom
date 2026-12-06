// Team & access: only the Owner sees this. The Owner decides who can do what.
import { h, clear, icon, field, toast, modal, timeAgo, badge } from '../ui.js';
import { api } from '../api.js';
import { isOwner, state } from '../app.js';

const LEVELS = [['none', 'No'], ['request', 'Needs approval'], ['allow', 'Yes']];

export async function render(page) {
  if (!isOwner()) throw new Error('Only the Owner can manage the team.');
  const data = await api.get('/api/users');
  const { users, perm_defs: defs, presets } = data;
  const locs = state.meta.all_locations;

  function summary(u) {
    if (u.is_owner) return 'Full access. Approves changes.';
    const yes = defs.filter((d) => u.perms[d.key] === 'allow').length;
    const ask = defs.filter((d) => u.perms[d.key] === 'request').length;
    const p = presets.find((x) => sameKeys(x.perms, u.perms));
    const where = u.locations.length ? ` · ${u.locations.length} location${u.locations.length > 1 ? 's' : ''} only` : '';
    return (p ? p.label + ': ' : '') + `${yes} allowed, ${ask} need approval${where}`;
  }

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Team & access'), h('p', { class: 'muted' }, 'Add the people who use Stockroom and decide what each one can do. You are the Owner: you have full access and approve changes.')),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => editUser(null) }, icon('plus'), 'Add person'))),
    h('div', { class: 'card flush' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, 'Person'), h('th', null, 'Access'), h('th', { class: 'hide-sm' }, 'Last signed in'), h('th'))),
      h('tbody', null, users.map((u) => h('tr', { class: u.active ? '' : 'dim' },
        h('td', null, h('div', { class: 'strong' }, u.name, ' ', u.is_owner ? badge('Owner', 'blue') : null, !u.active ? badge('Switched off', 'gray') : null), h('div', { class: 'muted small' }, u.username)),
        h('td', { class: 'small' }, summary(u)),
        h('td', { class: 'hide-sm muted small' }, timeAgo(u.last_login)),
        h('td', { class: 'num' }, h('button', { class: 'btn ghost small', onclick: () => editUser(u) }, u.is_owner ? 'Password' : 'Edit'))))))),
  );

  function editUser(u) {
    if (u?.is_owner) return setPassword(u);
    const isNew = !u;
    const perms = { ...(u?.perms || presets.find((p) => p.key === 'staff').perms) };
    const name = h('input', { value: u?.name || '', required: true, autofocus: true });
    const username = h('input', { value: u?.username || '', required: true, disabled: !isNew, autocapitalize: 'none' });
    const password = h('input', { type: 'text', required: isNew, value: isNew ? suggestPassword() : '', class: 'mono' });
    const active = h('input', { type: 'checkbox', checked: u ? u.active : true });
    const grid = h('div', { class: 'perm-grid' });
    const presetRow = h('div', { class: 'presets' });

    function drawPresets() {
      clear(presetRow).append(h('span', { class: 'muted small' }, 'Start from:'), ...presets.map((p) =>
        h('button', { type: 'button', class: 'chip' + (sameKeys(p.perms, perms) ? ' on' : ''), title: p.help, onclick: () => { Object.keys(perms).forEach((k) => delete perms[k]); Object.assign(perms, p.perms); drawGrid(); } }, p.label)));
    }
    function drawGrid() {
      clear(grid);
      let group = '';
      for (const d of defs) {
        if (d.group !== group) { group = d.group; grid.append(h('div', { class: 'perm-group' }, group)); }
        const cur = perms[d.key] || 'none';
        const seg = h('div', { class: 'seg', role: 'radiogroup', 'aria-label': d.label },
          LEVELS.filter(([v]) => v !== 'request' || d.approvable).map(([v, l]) => h('button', {
            type: 'button', role: 'radio', 'aria-checked': cur === v ? 'true' : 'false', class: 'seg-btn ' + v + (cur === v ? ' on' : ''),
            onclick: () => { if (v === 'none') delete perms[d.key]; else perms[d.key] = v; drawGrid(); },
          }, l)));
        grid.append(h('div', { class: 'perm-row' }, h('div', null, h('div', { class: 'strong' }, d.label), h('div', { class: 'muted small' }, d.help)), seg));
      }
      drawPresets();
    }
    drawGrid();

    const allLocs = h('input', { type: 'radio', name: 'locscope', checked: !u || u.locations.length === 0 });
    const someLocs = h('input', { type: 'radio', name: 'locscope', checked: u && u.locations.length > 0 });
    const locChecks = locs.map((l) => { const c = h('input', { type: 'checkbox', value: l.id, checked: u?.locations.includes(l.id) }); return [c, h('label', { class: 'check' }, c, ' ', l.name)]; });
    const locBox = h('div', { class: 'loc-checks', hidden: !someLocs.checked }, locChecks.map((x) => x[1]));
    [allLocs, someLocs].forEach((r) => r.addEventListener('change', () => { locBox.hidden = !someLocs.checked; }));

    modal({ title: isNew ? 'Add a person' : `Edit ${u.name}`, wide: true,
      body: h('div', null,
        h('div', { class: 'grid3' }, field('Name', name), field('Username', username, isNew ? 'They sign in with this.' : null),
          isNew ? field('Temporary password', password, "Give this to them. They'll choose their own when they first sign in.") : h('div')),
        h('h3', null, 'What can they do?'),
        h('p', { class: 'muted small' }, '“Needs approval” lets them make the change, but it waits for you to approve it before anything happens.'),
        presetRow, grid,
        h('h3', null, 'Which locations?'),
        h('label', { class: 'check' }, allLocs, ' All locations'),
        h('label', { class: 'check' }, someLocs, ' Only these:'),
        locBox,
        !isNew ? h('div', { class: 'danger-zone' },
          h('label', { class: 'check' }, active, ' Account switched on (untick to block them from signing in)'),
          h('button', { type: 'button', class: 'btn small', onclick: () => setPassword(u) }, icon('lock', 14), 'Set a new password')) : null),
      actions: [{ label: 'Cancel' }, { label: isNew ? 'Add person' : 'Save', kind: 'primary', submit: true, onClick: async () => {
        const body = { name: name.value, username: username.value, password: password.value, perms, active: active.checked,
          locations: someLocs.checked ? locChecks.filter(([c]) => c.checked).map(([c]) => Number(c.value)) : [] };
        if (someLocs.checked && body.locations.length === 0) { toast('Pick at least one location, or choose All locations.', 'error'); return false; }
        try {
          if (isNew) await api.post('/api/users', body); else await api.put(`/api/users/${u.id}`, body);
          if (isNew) showCredentials(body);
          else toast('Access updated.');
          clear(page); await render(page);
        } catch (e) { toast(e.message, 'error'); return false; }
      } }] });
  }

  function showCredentials(b) {
    modal({ title: `${b.name} can now sign in`, body: h('div', null,
      h('p', null, 'Send them these details:'),
      h('div', { class: 'creds mono' }, h('div', null, 'Address: ', location.origin), h('div', null, 'Username: ', b.username), h('div', null, 'Password: ', b.password)),
      h('p', { class: 'muted small' }, "They'll be asked to choose their own password the first time.")),
    actions: [{ label: 'Copy', onClick: () => { navigator.clipboard?.writeText(`Stockroom: ${location.origin}\nUsername: ${b.username}\nPassword: ${b.password}`); toast('Copied.'); return false; } }, { label: 'Done', kind: 'primary', submit: true }] });
  }

  function setPassword(u) {
    const pw = h('input', { type: 'text', value: suggestPassword(), class: 'mono', required: true, autofocus: true });
    modal({ title: `New password for ${u.name}`,
      body: h('div', null, field('New password', pw, u.id === state.me.id ? 'This is your own password.' : "They'll be signed out everywhere and asked to choose their own password next time.")),
      actions: [{ label: 'Cancel' }, { label: 'Set password', kind: 'primary', submit: true, onClick: async () => {
        try { await api.post(`/api/users/${u.id}/password`, { password: pw.value }); toast('Password changed.'); } catch (e) { toast(e.message, 'error'); return false; }
      } }] });
  }
}

function sameKeys(a, b) {
  const ka = Object.keys(a).filter((k) => a[k] !== 'none'), kb = Object.keys(b).filter((k) => b[k] !== 'none');
  return ka.length === kb.length && ka.every((k) => a[k] === b[k]);
}

function suggestPassword() {
  const words = ['amber', 'river', 'cedar', 'falcon', 'maple', 'harbor', 'copper', 'meadow', 'summit', 'lotus', 'orbit', 'pepper', 'stone', 'tiger', 'velvet'];
  const r = new Uint32Array(3);
  crypto.getRandomValues(r);
  return `${words[r[0] % words.length]}-${words[r[1] % words.length]}-${(r[2] % 900) + 100}`;
}

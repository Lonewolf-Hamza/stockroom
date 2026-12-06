// Import from Excel / CSV: upload, check each sheet, import. Each sheet becomes a category.
import { h, clear, icon, select, fmtQty, toast, emptyState, badge } from '../ui.js';
import { api, download } from '../api.js';
import { state, level, refreshMeta, actionResult, P, L } from '../app.js';

export async function render(page) {
  if (level('data.import') === 'none') throw new Error("You don't have permission to import. Ask your project manager for access.");
  const body = h('div');
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Import from Excel'), h('p', { class: 'muted' }, 'Bring in the workbook you use today. Nothing changes until you press Import.')),
      h('div', { class: 'actions' }, h('button', { class: 'btn', onclick: () => download(P('/import/template.xlsx')) }, icon('download'), 'Download a template'))),
    body);
  stepUpload(body);
}

function stepUpload(body) {
  clear(body);
  const input = h('input', { type: 'file', accept: '.xlsx,.xlsm,.csv,.tsv,.txt,.xls', hidden: true, onchange: () => input.files[0] && preview(body, input.files[0]) });
  const drop = h('label', { class: 'dropzone', tabindex: 0, onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') input.click(); } },
    icon('upload', 32), h('h3', null, 'Drop your Excel or CSV file here'), h('p', { class: 'muted' }, 'or click to choose a file (.xlsx or .csv)'), input);
  ['dragenter', 'dragover'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.add('over'); }));
  ['dragleave', 'drop'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.remove('over'); }));
  drop.addEventListener('drop', (e) => { const f = e.dataTransfer.files[0]; if (f) preview(body, f); });
  body.append(h('div', { class: 'card' }, drop,
    h('ul', { class: 'tips muted small' },
      h('li', null, 'Every sheet is read. Each sheet becomes a category (Laptops, Switches…) and its extra columns become that category\'s fields.'),
      h('li', null, 'Title rows above the column names are skipped. Column names like Asset ID, Serial No., Site, Department, Status and Assigned To are matched for you.'),
      h('li', null, 'Re-importing the same file updates what\'s there (matched by Asset ID / code, or serial) instead of adding duplicates.'))));
}

async function preview(body, file) {
  clear(body).append(h('div', { class: 'card center pad' }, 'Reading ', file.name, '…'));
  const fd = new FormData();
  fd.append('file', file);
  let p;
  try { p = await api.upload(P('/import/preview'), fd); } catch (e) { toast(e.message, 'error'); return stepUpload(body); }
  stepSheets(body, file, p);
}

function stepSheets(body, file, p) {
  clear(body);
  const opts = [['', "Don't import"], ...p.fields.map((f) => [f.key, f.label + (f.asset ? ' (equipment)' : '')]), ['custom', 'Extra field (keep as a column)']];
  const existing = new Map(state.meta.categories.map((c) => [c.name.toLowerCase(), c]));
  const sheets = p.sheets.map((s) => ({ ...s, on: s.likely !== false, category: s.name, mapping: [...s.mapping] }));
  const update = h('input', { type: 'checkbox', checked: true });
  const summary = h('div', { class: 'muted' });
  const btn = h('button', { class: 'btn primary', type: 'button' }, 'Import');
  const list = h('div', { class: 'sheet-list' });

  function check() {
    const on = sheets.filter((s) => s.on);
    const bad = on.filter((s) => !s.mapping.some((m) => ['name', 'sku', 'serial', 'brand', 'model'].includes(m)));
    const rows = on.reduce((n, s) => n + s.rows.length, 0);
    btn.disabled = !on.length || bad.length > 0;
    clear(summary).append(bad.length
      ? h('span', { class: 'danger-text' }, `${bad.map((s) => s.name).join(', ')}: choose which column has the name, code or model.`)
      : on.length ? `${fmtQty(rows)} rows in ${on.length} sheet${on.length > 1 ? 's' : ''} ready to import.` : 'Tick at least one sheet.');
  }

  function sheetCard(s) {
    const sample = (i) => s.rows.slice(0, 3).map((r) => r[i]).filter((v) => v && v.trim()).join(', ');
    const selects = [];
    const mapTable = h('table', { class: 'table map' },
      h('thead', null, h('tr', null, h('th', null, 'Your column'), h('th', null, 'Example values'), h('th', null, 'Import as'))),
      h('tbody', null, s.headers.map((hd, i) => {
        const sel = select(opts, s.mapping[i], { 'aria-label': 'Import ' + hd + ' as', onchange: (e) => {
          if (e.target.value && e.target.value !== 'custom') s.mapping.forEach((m, j) => { if (j !== i && m === e.target.value) { s.mapping[j] = ''; selects[j].value = ''; } });
          s.mapping[i] = e.target.value; check();
        } });
        selects.push(sel);
        return h('tr', null, h('td', { class: 'strong' }, hd), h('td', { class: 'muted small ellipsis' }, sample(i) || '–'), h('td', null, sel));
      })));
    const details = h('details', null, h('summary', null, 'Columns and first rows'), mapTable,
      h('div', { class: 'scroll-x' }, h('table', { class: 'table small' },
        h('thead', null, h('tr', null, s.headers.map((x) => h('th', null, x)))),
        h('tbody', null, s.rows.slice(0, 5).map((r) => h('tr', null, r.map((c) => h('td', null, c))))))));
    const name = h('input', { value: s.category, 'aria-label': 'Category name', oninput: (e) => { s.category = e.target.value; tag(); } });
    const ex = h('span');
    const tag = () => { const c = existing.get(s.category.trim().toLowerCase()); clear(ex).append(c ? badge('adds to existing ' + (c.kind === 'asset' ? 'equipment' : 'stock') + ' category', 'gray') : badge('new category', 'blue')); };
    tag();
    const kind = select([['asset', 'Equipment (one by one)'], ['stock', 'Stock (quantities)']], s.kind, { 'aria-label': 'Kind', onchange: (e) => { s.kind = e.target.value; } });
    const on = h('input', { type: 'checkbox', checked: s.on, onchange: (e) => { s.on = e.target.checked; card.classList.toggle('dim', !s.on); check(); } });
    const card = h('div', { class: 'card sheet' + (s.on ? '' : ' dim') },
      h('div', { class: 'sheet-head' },
        h('label', { class: 'check strong' }, on, ' ', s.name),
        h('span', { class: 'muted small' }, `${fmtQty(s.rows.length)} rows` + (s.skipped ? ` · ${s.skipped} empty placeholder rows left out` : '')),
        s.likely === false ? badge("doesn't look like a list of items", 'warn') : null),
      h('div', { class: 'sheet-opts' }, h('label', { class: 'small muted' }, 'Category'), name, ex, kind),
      details);
    return card;
  }

  sheets.forEach((s) => list.append(sheetCard(s)));

  btn.addEventListener('click', async () => {
    const payload = sheets.filter((s) => s.on).map((s) => ({
      category: s.category.trim(), kind: s.kind, fields: s.headers.filter((_, i) => s.mapping[i] === 'custom'),
      rows: s.rows.map((r) => {
        const o = { custom: {} };
        s.mapping.forEach((m, i) => {
          if (!m) return;
          if (m === 'custom') { if (r[i]) o.custom[s.headers[i]] = r[i]; } else o[m] = r[i];
        });
        return o;
      }),
    }));
    btn.disabled = true; btn.textContent = 'Importing…';
    try {
      const res = await api.post(P('/import'), { sheets: payload, update_existing: update.checked, file_name: file.name });
      if (actionResult(res, 'Import finished.') === 'pending') {
        clear(body).append(emptyState('inbox', 'Sent for approval', 'The import will happen once a manager approves it.'));
        return;
      }
      await refreshMeta();
      const r = res.result;
      clear(body).append(h('div', { class: 'card center pad' },
        icon('check', 32), h('h2', null, 'Import finished'),
        h('p', null, `${r.created} new, ${r.updated} updated, ${r.skipped} skipped.`),
        r.categories || r.locations ? h('p', { class: 'muted' }, `Also created ${r.categories} categor${r.categories === 1 ? 'y' : 'ies'} and ${r.locations} location${r.locations === 1 ? '' : 's'}.`) : null,
        h('div', { class: 'btn-row center' }, h('a', { class: 'btn primary', href: L(''), 'data-link': true }, 'Go to dashboard'),
          h('a', { class: 'btn', href: L('/items'), 'data-link': true }, 'See items'), h('button', { class: 'btn', onclick: () => stepUpload(body) }, 'Import another file'))));
    } catch (e) { toast(e.message, 'error'); btn.disabled = false; btn.textContent = 'Import'; }
  });

  body.append(
    h('div', { class: 'card' },
      h('div', { class: 'card-head' }, h('h2', null, `${file.name}: ${sheets.length} sheet${sheets.length > 1 ? 's' : ''} found`)),
      h('p', { class: 'muted small' }, 'Untick sheets you don\'t want, such as summaries or notes. Open "Columns" to change how a column is read.')),
    list,
    h('div', { class: 'card' },
      h('label', { class: 'check' }, update, ' Update items that already exist (matched by Asset ID / code, or serial number)'),
      h('div', { class: 'form-foot spread' }, summary, h('div', { class: 'btn-row' }, h('button', { class: 'btn ghost', onclick: () => stepUpload(body) }, 'Choose another file'), btn))));
  check();
}

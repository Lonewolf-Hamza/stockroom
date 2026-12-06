// Import from Excel / CSV in three steps: upload, match columns, import.
import { h, clear, icon, select, fmtQty, toast, emptyState } from '../ui.js';
import { api, download } from '../api.js';
import { level, refreshMeta, actionResult } from '../app.js';

export async function render(page) {
  if (level('data.import') === 'none') throw new Error("You don't have permission to import. Ask the Owner for access.");
  const body = h('div');
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Import from Excel'), h('p', { class: 'muted' }, 'Bring in the spreadsheet you use today. Nothing changes until you press Import.')),
      h('div', { class: 'actions' }, h('button', { class: 'btn', onclick: () => download('/api/import/template.xlsx') }, icon('download'), 'Download a template'))),
    body);
  stepUpload(body);
}

function stepUpload(body, file) {
  clear(body);
  const input = h('input', { type: 'file', accept: '.xlsx,.xlsm,.csv,.tsv,.txt,.xls', hidden: true, onchange: () => input.files[0] && preview(body, input.files[0]) });
  const drop = h('label', { class: 'dropzone', tabindex: 0, onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') input.click(); } },
    icon('upload', 32), h('h3', null, 'Drop your Excel or CSV file here'), h('p', { class: 'muted' }, 'or click to choose a file (.xlsx or .csv)'), input);
  ['dragenter', 'dragover'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.add('over'); }));
  ['dragleave', 'drop'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.remove('over'); }));
  drop.addEventListener('drop', (e) => { const f = e.dataTransfer.files[0]; if (f) preview(body, f); });
  body.append(h('div', { class: 'card' }, drop,
    h('ul', { class: 'tips muted small' },
      h('li', null, 'One row per item, with column names in the first row. Common names (Name, SKU, Qty, Price, Location…) are matched for you.'),
      h('li', null, 'Quantities set the stock to exactly that number at the location. Re-importing the same file is safe.'),
      h('li', null, 'Items are matched by SKU (or by name if there\'s no SKU), so existing items are updated instead of duplicated.'))));
  if (file) preview(body, file);
}

async function preview(body, file, sheet) {
  clear(body).append(h('div', { class: 'card center pad' }, 'Reading ', file.name, '…'));
  const fd = new FormData();
  fd.append('file', file);
  if (sheet) fd.append('sheet', sheet);
  let p;
  try { p = await api.upload('/api/import/preview', fd); } catch (e) { toast(e.message, 'error'); return stepUpload(body); }
  stepMap(body, file, p);
}

function stepMap(body, file, p) {
  clear(body);
  const opts = [['', "Don't import"], ...p.fields.map((f) => [f.key, f.label]), ['custom', 'Custom field (keep as extra detail)']];
  const mapping = p.mapping.map((m, i) => m || (p.headers[i].match(/^Column \d+$/) ? '' : 'custom'));
  const sample = (i) => p.rows.slice(0, 3).map((r) => r[i]).filter((v) => v && v.trim()).join(', ');
  const update = h('input', { type: 'checkbox', checked: true });
  const summary = h('div', { class: 'muted' });
  const btn = h('button', { class: 'btn primary', type: 'button' }, 'Import');

  function check() {
    const hasName = mapping.includes('name') || mapping.includes('sku');
    btn.disabled = !hasName;
    clear(summary).append(hasName
      ? `${fmtQty(p.rows.length)} rows ready to import.`
      : h('span', { class: 'danger-text' }, 'Choose which column has the item name (or SKU).'));
  }

  const mapRows = p.headers.map((hd, i) => {
    const sel = select(opts, mapping[i], { 'aria-label': 'Import ' + hd + ' as', onchange: (e) => {
      // A standard field can only be used once.
      if (e.target.value && e.target.value !== 'custom') mapping.forEach((m, j) => { if (j !== i && m === e.target.value) { mapping[j] = ''; selects[j].value = ''; } });
      mapping[i] = e.target.value; check();
    } });
    return [h('tr', null, h('td', { class: 'strong' }, hd), h('td', { class: 'muted small ellipsis' }, sample(i) || '–'), h('td', null, sel)), sel];
  });
  const selects = mapRows.map((x) => x[1]);

  btn.addEventListener('click', async () => {
    const rows = p.rows.map((r) => {
      const o = { custom: {} };
      mapping.forEach((m, i) => {
        if (!m) return;
        if (m === 'custom') { if (r[i]) o.custom[p.headers[i]] = r[i]; } else o[m] = r[i];
      });
      return o;
    });
    btn.disabled = true; btn.textContent = 'Importing…';
    try {
      const res = await api.post('/api/import', { rows, update_existing: update.checked, file_name: file.name });
      if (actionResult(res, 'Import finished.') === 'pending') {
        clear(body).append(emptyState('inbox', 'Sent to the Owner', 'The import will happen once the Owner approves it.'));
        return;
      }
      await refreshMeta();
      const r = res.result;
      clear(body).append(h('div', { class: 'card center pad' },
        icon('check', 32), h('h2', null, 'Import finished'),
        h('p', null, `${r.created} new items, ${r.updated} updated, ${r.skipped} skipped. Stock set on ${r.stock_set} rows.`),
        h('div', { class: 'btn-row center' }, h('a', { class: 'btn primary', href: '/items', 'data-link': true }, 'See items'), h('button', { class: 'btn', onclick: () => stepUpload(body) }, 'Import another file'))));
    } catch (e) { toast(e.message, 'error'); btn.disabled = false; btn.textContent = 'Import'; }
  });

  body.append(h('div', { class: 'card' },
    h('div', { class: 'card-head' }, h('h2', null, 'Match your columns'), h('span', { class: 'muted small' }, file.name)),
    p.sheets && p.sheets.length > 1 ? h('div', { class: 'field inline' }, h('label', null, 'Sheet'), select(p.sheets.map((s) => [s, s]), p.sheet, { onchange: (e) => preview(body, file, e.target.value) })) : null,
    h('table', { class: 'table map' }, h('thead', null, h('tr', null, h('th', null, 'Your column'), h('th', null, 'Example values'), h('th', null, 'Import as'))), h('tbody', null, mapRows.map((x) => x[0]))),
    h('label', { class: 'check' }, update, ' Update items that already exist (matched by SKU, or by name)'),
    h('div', { class: 'form-foot spread' }, summary, h('div', { class: 'btn-row' }, h('button', { class: 'btn ghost', onclick: () => stepUpload(body) }, 'Choose another file'), btn))),
  h('div', { class: 'card flush' }, h('div', { class: 'card-head pad' }, h('h2', null, 'First rows')),
    h('div', { class: 'scroll-x' }, h('table', { class: 'table small' },
      h('thead', null, h('tr', null, p.headers.map((x) => h('th', null, x)))),
      h('tbody', null, p.rows.slice(0, 8).map((r) => h('tr', null, r.map((c) => h('td', null, c)))))))));
  check();
}

// Import from Excel / CSV: upload, check each sheet, import. Each sheet becomes a category.
import { h, clear, icon, select, fmtQty, toast, emptyState, badge } from '../ui.js';
import { api, download } from '../api.js';
import { state, level, refreshMeta, actionResult, P, L, kindLabel, KINDS } from '../app.js';

export async function render(page) {
  if (level('data.import') === 'none') throw new Error("You don't have permission to import. Ask your project manager for access.");
  const body = h('div');
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Import from Excel'), h('p', { class: 'muted' }, 'Bring in the workbook you use today. Nothing changes until you press Import.'))),
    body);
  stepUpload(body);
}

const steps = (now) => h('ol', { class: 'import-steps', 'aria-label': 'Steps' }, ['Upload', 'Check', 'Done'].map((l, i) =>
  h('li', { class: i < now ? 'past' : '', 'aria-current': i === now ? 'step' : null }, h('span', null, String(i + 1)), l)));

function stepUpload(body) {
  clear(body).append(steps(0));
  const input = h('input', { type: 'file', accept: '.xlsx,.xlsm,.csv,.tsv,.txt,.xls', hidden: true, onchange: () => input.files[0] && preview(body, input.files[0]) });
  const drop = h('label', { class: 'dropzone', tabindex: 0, onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') input.click(); } },
    icon('upload', 32), h('h3', null, 'Drop your Excel or CSV file here'), h('p', { class: 'muted' }, 'or click to choose a file (.xlsx or .csv)'), input);
  ['dragenter', 'dragover'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.add('over'); }));
  ['dragleave', 'drop'].forEach((ev) => drop.addEventListener(ev, (e) => { e.preventDefault(); drop.classList.remove('over'); }));
  drop.addEventListener('drop', (e) => { const f = e.dataTransfer.files[0]; if (f) preview(body, f); });
  body.append(sampleCard(), h('div', { class: 'card' }, drop,
    h('ul', { class: 'tips muted small' },
      h('li', null, 'Every sheet is read. Each sheet becomes a category (Laptops, Switches…) and its extra columns become that category\'s fields.'),
      h('li', null, 'Title rows above the headings are skipped. If the wrong row is taken as the headings, you can choose the right one in the next step, and say what each column is.'),
      h('li', null, 'Re-importing the same file updates what\'s there (matched by Asset ID / code, or serial) instead of adding duplicates.'))));
}

// How to lay out a sheet, with a small picture of one and the sample workbook to download.
function sampleCard() {
  const cols = ['Code', 'Name', 'Site', 'Location', 'Quantity', 'Unit', 'Cost'];
  const rows = [['GLV-M', 'Nitrile gloves, medium', 'Head Office', 'Store room', '120', 'box', '4.50'], ['BLT-10', 'Hex bolt M10 x 50', 'Head Office', 'Store room', '850', 'pcs', '0.12']];
  return h('div', { class: 'card' },
    h('div', { class: 'card-head wrap' }, h('h2', null, 'How to arrange your sheet'),
      h('button', { class: 'btn primary', onclick: () => download(P('/import/template.xlsx')) }, icon('download'), 'Download the sample template')),
    h('p', { class: 'muted' }, 'One sheet per category (its name becomes the category). Headings in the first row, then one item per row:'),
    h('div', { class: 'scroll-x' }, h('table', { class: 'table small sample' },
      h('thead', null, h('tr', null, h('th', { class: 'muted' }, ''), cols.map((c) => h('th', null, c)))),
      h('tbody', null,
        h('tr', null, h('td', { class: 'muted' }, '1'), cols.map((c) => h('td', { class: 'strong' }, c))),
        rows.map((r, i) => h('tr', null, h('td', { class: 'muted' }, String(i + 2)), r.map((c) => h('td', null, c))))))),
    h('p', { class: 'muted small' }, 'The sample has step-by-step instructions, a stock sheet and an equipment sheet to copy, notes on every heading, drop-down lists for Status and Condition, and a guide to every column name Stockroom recognises.'));
}

// headerRows: the heading row chosen for each sheet; keep: what was chosen before, to carry over.
async function preview(body, file, headerRows = {}, keep = null) {
  clear(body).append(h('div', { class: 'card center pad' }, 'Reading ', file.name, '…'));
  const fd = new FormData();
  fd.append('file', file);
  if (Object.keys(headerRows).length) fd.append('header_rows', JSON.stringify(headerRows));
  let p;
  try { p = await api.upload(P('/import/preview'), fd); } catch (e) { toast(e.message, 'error'); return stepUpload(body); }
  stepSheets(body, file, p, headerRows, keep);
}

function stepSheets(body, file, p, headerRows, keep) {
  clear(body).append(steps(1));
  const opts = [['', "Don't import"], ...p.fields.map((f) => [f.key, f.label + (f.asset ? ' (equipment)' : '')]), ['custom', 'Extra field (keep as a column)']];
  const existing = new Map(state.meta.categories.map((c) => [c.name.toLowerCase(), c]));
  const sheets = p.sheets.map((s) => {
    const was = keep?.get(s.name);
    const sameHeads = was && was.header_row === s.header_row;
    return { ...s, on: was ? was.on : s.likely !== false, category: was ? was.category : s.name, kind: was ? was.kind : s.kind,
      mapping: sameHeads ? [...was.mapping] : [...s.mapping], open: was ? was.open : p.sheets.length <= 4 || s.likely !== false };
  });
  // Re-read the file with a different heading row for one sheet, keeping everything else as it is.
  // Choosing the headings means they want that sheet, so it's ticked.
  const chooseHeaderRow = (s, row) => {
    const keepNow = new Map(sheets.map((x) => [x.name, x.name === s.name ? { ...x, on: true, open: true } : x]));
    preview(body, file, { ...headerRows, [s.name]: row }, keepNow);
  };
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
    // Which row has the headings: each of the first rows, shown with what's in it.
    const rowLabel = (r, i) => {
      const txt = r.filter((c) => c).join(' · ');
      return `Row ${i + 1}: ${txt.length > 90 ? txt.slice(0, 90) + '…' : txt || '(empty)'}`;
    };
    const headSel = select(s.top.map((r, i) => [String(i), rowLabel(r, i)]), String(s.header_row),
      { 'aria-label': 'Row with the headings', onchange: (e) => chooseHeaderRow(s, Number(e.target.value)) });
    const missingIdent = () => !s.mapping.some((m) => ['name', 'sku', 'serial', 'brand', 'model'].includes(m));
    const warn = h('div');
    const drawWarn = () => clear(warn).append(missingIdent()
      ? h('div', { class: 'notice warn' }, icon('alert'), h('span', null, 'Choose which column has the item name, code, serial or model. If the headings look wrong, pick the right row above.'))
      : null);
    drawWarn();
    selects.forEach((sel) => sel.addEventListener('change', drawWarn));
    const details = h('details', { open: s.open, ontoggle: (e) => { s.open = e.target.open; } }, h('summary', null, 'Headings and columns'),
      h('div', { class: 'field' }, h('label', null, 'Which row has the headings?'), headSel,
        h('div', { class: 'hint' }, 'Usually the row with names like Item, Code, Quantity. Rows above it are skipped.')),
      s.rows.length ? null : h('div', { class: 'notice warn' }, icon('alert'), h('span', null, 'There are no items under this row. Pick the row that has the headings.')),
      h('h3', null, 'What is each column?'),
      h('p', { class: 'muted small' }, 'Stockroom guessed from the headings. Change any that are wrong, or choose "Don\'t import" to leave a column out.'),
      warn, mapTable,
      h('h3', null, 'First rows'),
      h('div', { class: 'scroll-x' }, h('table', { class: 'table small' },
        h('thead', null, h('tr', null, s.headers.map((x) => h('th', null, x)))),
        h('tbody', null, s.rows.slice(0, 5).map((r) => h('tr', null, r.map((c) => h('td', null, c))))))));
    const name = h('input', { value: s.category, 'aria-label': 'Category name', oninput: (e) => { s.category = e.target.value; tag(); } });
    const ex = h('span');
    const tag = () => { const c = existing.get(s.category.trim().toLowerCase()); clear(ex).append(c ? badge(`adds to existing ${kindLabel(c.kind)} category`, 'gray') : badge('new category', 'blue')); };
    tag();
    const kind = select(KINDS.map((k) => [k, `${kindLabel(k)} (${k === 'asset' ? 'one by one' : k === 'stock' ? 'counted, kept' : 'counted, used up'})`]), s.kind, { 'aria-label': 'Kind', onchange: (e) => { s.kind = e.target.value; } });
    const on = h('input', { type: 'checkbox', checked: s.on, onchange: (e) => { s.on = e.target.checked; card.classList.toggle('dim', !s.on); check(); } });
    const card = h('div', { class: 'card sheet' + (s.on ? '' : ' dim') },
      h('div', { class: 'sheet-head' },
        h('label', { class: 'check strong' }, on, ' ', s.name),
        h('span', { class: 'muted small' }, `${fmtQty(s.rows.length)} rows` + (s.skipped ? ` · ${s.skipped} empty placeholder rows left out` : '')),
        s.likely === false ? badge("doesn't look like a list of items: check which row has the headings", 'warn') : null),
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
      clear(body).append(steps(2), h('div', { class: 'card center pad' },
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
      h('p', { class: 'muted small' }, 'Untick sheets you don\'t want, such as summaries or notes. Under "Headings and columns" you can choose the row with the headings and what each column is.')),
    list,
    h('div', { class: 'card' },
      h('label', { class: 'check' }, update, ' Update items that already exist (matched by Asset ID / code, or serial number)'),
      h('div', { class: 'form-foot spread' }, summary, h('div', { class: 'btn-row' }, h('button', { class: 'btn ghost', onclick: () => stepUpload(body) }, 'Choose another file'), btn))));
  check();
}

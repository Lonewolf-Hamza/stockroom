// The desktop app's welcome screen: use Stockroom on this computer, or connect to the company's server.
const $ = (id) => document.getElementById(id);

async function call(path, body) {
  const res = await fetch('/desktop/api/' + path, {
    method: body ? 'POST' : 'GET',
    headers: body ? { 'Content-Type': 'application/json', 'X-Stockroom': '1' } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || 'Something went wrong.');
  return data;
}

function busy(form, on, text) {
  const btn = form.querySelector('button');
  btn.disabled = on;
  if (text) btn.textContent = text;
}

function showError(form, msg) {
  const el = form.querySelector('.error');
  el.textContent = msg || '';
  el.hidden = !msg;
}

async function init() {
  const st = await call('state');
  if (st.problem) { $('problem').textContent = st.problem; $('problem').hidden = false; }
  $('share').checked = !!st.share;
  if (st.server) $('server').value = st.server.replace(/^http:\/\//, '').replace(/\/$/, '');
  if (st.mode === 'local') { $('local').classList.add('active'); $('cur-local').hidden = false; }
  if (st.mode === 'remote') { $('remote').classList.add('active'); $('cur-remote').hidden = false; }
  if (st.mode === 'remote' && st.problem) $('server').focus();
  $('foot').textContent = 'Stockroom ' + st.version + ' · data folder: ' + st.data;
}

$('local').addEventListener('submit', async (e) => {
  e.preventDefault();
  const form = e.currentTarget;
  showError(form, '');
  busy(form, true, 'Starting…');
  try {
    const res = await call('local', { share: $('share').checked });
    if (res.share_urls && res.share_urls.length) {
      document.querySelector('.choices').hidden = true;
      $('problem').hidden = true;
      $('share-urls').replaceChildren(...res.share_urls.map((u) => Object.assign(document.createElement('li'), { textContent: u })));
      $('shared').hidden = false;
      $('continue').onclick = () => { location.href = res.go; };
      return;
    }
    location.href = res.go;
  } catch (err) {
    showError(form, err.message);
    busy(form, false, 'Start');
  }
});

$('remote').addEventListener('submit', async (e) => {
  e.preventDefault();
  const form = e.currentTarget;
  showError(form, '');
  busy(form, true, 'Connecting…');
  try {
    const res = await call('remote', { server: $('server').value });
    location.href = res.go;
  } catch (err) {
    showError(form, err.message);
    busy(form, false, 'Connect');
  }
});

init().catch((err) => { $('problem').textContent = err.message; $('problem').hidden = false; });

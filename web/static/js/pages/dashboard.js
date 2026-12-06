import { h, icon, fmtQty, fmtMoney, timeAgo, emptyState, MOVE_LABEL } from '../ui.js';
import { api } from '../api.js';
import { state, can, level, isOwner } from '../app.js';

export async function render(page) {
  const d = await api.get('/api/dashboard');
  const hour = new Date().getHours();
  const greet = hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening';

  page.append(h('div', { class: 'page-head' },
    h('div', null, h('h1', null, `${greet}, ${state.me.name.split(' ')[0]}`), h('p', { class: 'muted' }, state.company)),
    quickActions()));

  if (d.pending > 0) {
    page.append(h('a', { class: 'notice warn link', href: '/approvals', 'data-link': true }, icon('inbox'),
      h('span', null, isOwner()
        ? `${d.pending} change${d.pending > 1 ? 's are' : ' is'} waiting for your approval.`
        : `${d.pending} of your request${d.pending > 1 ? 's are' : ' is'} waiting for the Owner.`),
      h('span', { class: 'go' }, isOwner() ? 'Review' : 'View')));
  }

  if (!can('items.view')) {
    page.append(emptyState('lock', "You don't have access to the inventory yet", 'Ask the Owner to give you access.'));
    return;
  }

  if (d.items === 0) {
    page.append(h('div', { class: 'card onboarding' },
      h('h2', null, 'Get started'),
      h('p', { class: 'muted' }, 'Bring in what you already have, or start adding items one by one.'),
      h('div', { class: 'steps' },
        level('data.import') !== 'none' ? step('upload', 'Import your Excel sheet', 'Already tracking stock in Excel? Upload it and match the columns.', '/import') : null,
        level('items.create') !== 'none' ? step('plus', 'Add an item', 'Name, code, price, and how many you have.', '/items/new') : null,
        can('setup.manage') ? step('pin', 'Set up your locations', 'Warehouses, shops, shelves, vans: wherever stock is kept.', '/locations') : null,
        isOwner() ? step('users', 'Invite your team', 'Decide who can see, change or approve what.', '/team') : null)));
    return;
  }

  const stats = h('div', { class: 'stats' },
    stat('Items', fmtQty(d.items), null, '/items'),
    stat('Units in stock', fmtQty(d.units), `across ${d.locations} location${d.locations === 1 ? '' : 's'}`, '/locations'),
    d.value != null ? stat('Stock value', fmtMoney(d.value), 'at cost') : null,
    stat('Low stock', fmtQty(d.low_count), d.low_count ? 'at or below reorder level' : 'all good', '/items?low=1', d.low_count ? 'warn' : 'ok'),
  );
  page.append(stats);

  const low = h('section', { class: 'card' },
    h('div', { class: 'card-head' }, h('h2', null, 'Running low'), d.low_count > d.low.length ? h('a', { href: '/items?low=1', 'data-link': true }, 'See all') : null),
    d.low.length === 0
      ? h('p', { class: 'muted pad' }, 'Nothing is below its reorder level. Set reorder levels on items to get warnings here.')
      : h('table', { class: 'table' }, h('tbody', null, d.low.map((x) => h('tr', null,
        h('td', null, h('a', { href: `/items/${x.id}`, 'data-link': true }, x.name), x.sku ? h('div', { class: 'muted small' }, x.sku) : null),
        h('td', { class: 'num' }, h('span', { class: 'qty ' + (x.qty <= 0 ? 'out' : 'low') }, fmtQty(x.qty)), ' ', h('span', { class: 'muted small' }, x.unit)),
        h('td', { class: 'num muted small' }, 'reorder at ', fmtQty(x.reorder_level)))))));

  const recent = h('section', { class: 'card' },
    h('div', { class: 'card-head' }, h('h2', null, 'Recent stock changes'), h('a', { href: '/history', 'data-link': true }, 'All history')),
    d.recent.length === 0 ? h('p', { class: 'muted pad' }, 'No stock changes yet.') :
      h('ul', { class: 'feed' }, d.recent.map((m) => h('li', null,
        h('span', { class: 'dot ' + m.type }),
        h('div', null,
          h('div', null, h('b', null, MOVE_LABEL[m.type] || m.type), ' ', moveQty(m), ' ', h('a', { href: `/items/${m.item_id}`, 'data-link': true }, m.item_name), placeText(m)),
          h('div', { class: 'muted small' }, (m.user || 'Someone') + ' · ' + timeAgo(m.created_at) + (m.approved_by ? ' · approved by ' + m.approved_by : '')))))));

  page.append(h('div', { class: 'grid2 top' }, low, recent));
}

function moveQty(m) {
  const sign = m.type === 'issue' ? '−' : m.type === 'transfer' ? '' : m.qty < 0 ? '−' : '+';
  return h('span', { class: 'mono' }, sign + fmtQty(Math.abs(m.qty)) + ' ' + m.unit);
}

function placeText(m) {
  if (m.type === 'transfer') return ` from ${m.from} to ${m.to}`;
  if (m.from) return ` from ${m.from}`;
  if (m.to) return ` at ${m.to}`;
  return '';
}

function quickActions() {
  const b = [];
  if (level('stock.receive') !== 'none') b.push(h('a', { class: 'btn', href: '/stock/receive', 'data-link': true }, icon('in'), 'Receive'));
  if (level('stock.issue') !== 'none') b.push(h('a', { class: 'btn', href: '/stock/issue', 'data-link': true }, icon('out'), 'Take out'));
  if (level('items.create') !== 'none') b.push(h('a', { class: 'btn primary', href: '/items/new', 'data-link': true }, icon('plus'), 'Add item'));
  return h('div', { class: 'actions' }, b);
}

function stat(label, value, sub, href, kind = '') {
  const inner = [h('div', { class: 'stat-label' }, label), h('div', { class: 'stat-value' }, value), sub ? h('div', { class: 'stat-sub' }, sub) : null];
  return href ? h('a', { class: 'stat ' + kind, href, 'data-link': true }, inner) : h('div', { class: 'stat ' + kind }, inner);
}

function step(ic, title, text, href) {
  return h('a', { class: 'step', href, 'data-link': true }, h('div', { class: 'step-icon' }, icon(ic, 22)), h('div', null, h('h3', null, title), h('p', { class: 'muted' }, text)));
}

export { moveQty, placeText };

import { h, icon, fmtQty, fmtMoney, timeAgo, emptyState, MOVE_LABEL } from '../ui.js';
import { api } from '../api.js';
import { state, can, level, isFull, P, L, on, kindLabel } from '../app.js';

export async function render(page) {
  const d = await api.get(P('/dashboard'));
  const hour = new Date().getHours();
  const greet = hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening';

  page.append(h('div', { class: 'page-head' },
    h('div', null, h('h1', null, `${greet}, ${state.me.name.split(' ')[0]}`), h('p', { class: 'muted' }, state.project.name)),
    quickActions()));

  if (d.pending > 0) {
    page.append(h('a', { class: 'notice warn link', href: L('/approvals'), 'data-link': true }, icon('inbox'),
      h('span', null, isFull()
        ? `${d.pending} change${d.pending > 1 ? 's are' : ' is'} waiting for your approval.`
        : `${d.pending} of your request${d.pending > 1 ? 's are' : ' is'} waiting for approval.`),
      h('span', { class: 'go' }, isFull() ? 'Review' : 'View')));
  }

  if (!can('items.view')) {
    page.append(emptyState('lock', "You don't have access to the inventory yet", 'Ask your project manager to give you access.'));
    return;
  }

  if (d.items === 0) {
    if (state.ownOnly) { page.append(emptyState('box', 'Nothing is assigned to you yet', 'Equipment assigned to you will show up here.')); return; }
    page.append(h('div', { class: 'card onboarding' },
      h('h2', null, 'Get started'),
      h('p', { class: 'muted' }, 'Bring in what you already have, or start adding items one by one.'),
      h('div', { class: 'steps' },
        level('data.import') !== 'none' ? step('upload', 'Import your Excel workbook', 'Each sheet becomes a type of equipment, with its own columns.', L('/import')) : null,
        level('items.create') !== 'none' ? step('plus', 'Add an item', 'Stock you count, or equipment you track one by one.', L('/items/new')) : null,
        can('setup.manage') && on('locations') ? step('pin', 'Set up your sites', 'Offices, warehouses, departments: wherever things are kept.', L('/locations')) : null,
        isFull() ? step('users', 'Add your team', 'Decide who can see, change or approve what.', L('/team')) : null)));
    return;
  }

  const stockItems = d.items - (d.assets || 0); // everything counted: stock and accessories
  const consumables = d.consumables || 0;
  const spares = stockItems - consumables;
  const faulty = (d.by_condition?.not_working || 0) + (d.by_condition?.partial || 0);
  const stats = h('div', { class: 'stats' },
    state.ownOnly && d.mine != null ? stat('Assigned to me', fmtQty(d.mine), null, L('/items?mine=1')) : null,
    d.assets ? stat(kindLabel('asset'), fmtQty(d.assets), `${d.by_status?.deployed || 0} deployed · ${d.by_status?.in_stock || 0} in stock`, L('/items?kind=asset')) : null,
    d.assets ? stat('Faulty', fmtQty(faulty),
      on('faults') ? `${d.open_tickets} open fault ticket${d.open_tickets === 1 ? '' : 's'}` : 'need attention', L('/items?faulty=1'), (d.by_condition?.not_working || 0) ? 'warn' : 'ok') : null,
    spares > 0 ? stat(kindLabel('stock'), fmtQty(spares), `item${spares === 1 ? '' : 's'} kept in stock`, L('/items?kind=stock')) : null,
    consumables > 0 ? stat(kindLabel('consumable'), fmtQty(consumables), `item${consumables === 1 ? '' : 's'} that get used up`, L('/items?kind=consumable')) : null,
    stockItems > 0 ? stat('Units in stock', fmtQty(d.units), 'all counted items', L('/items?kind=counted')) : null,
    d.value != null ? stat('Value', fmtMoney(d.value), 'at cost') : null,
    stockItems > 0 ? stat('Low stock', fmtQty(d.low_count), d.low_count ? 'at or below reorder level' : 'all good', L('/items?low=1'), d.low_count ? 'warn' : 'ok') : null,
  );
  page.append(stats);

  const cards = [];
  if (d.asset_categories?.length) {
    const max = Math.max(...d.asset_categories.map((c) => c.total));
    cards.push(h('section', { class: 'card' },
      h('div', { class: 'card-head' }, h('h2', null, `${kindLabel('asset')} by type`)),
      h('table', { class: 'table' },
        h('thead', null, h('tr', null, h('th', null, 'Type'), h('th', { class: 'num' }, 'Total'), h('th', { class: 'num' }, 'In stock'), h('th', { class: 'num' }, 'Faulty'), h('th', { class: 'hide-sm' }))),
        h('tbody', null, d.asset_categories.map((c) => h('tr', null,
          h('td', null, h('a', { href: L(`/items?category=${c.id}`), 'data-link': true }, c.name)),
          h('td', { class: 'num' }, fmtQty(c.total)),
          h('td', { class: 'num' }, fmtQty(c.in_stock)),
          h('td', { class: 'num' }, c.faulty ? h('a', { class: 'qty low', href: L(`/items?category=${c.id}&faulty=1`), 'data-link': true }, fmtQty(c.faulty)) : h('span', { class: 'muted' }, '0')),
          h('td', { class: 'hide-sm bar-cell' }, bar(c, max))))))));
  }
  if (d.by_condition && d.assets) {
    const order = ['working', 'partial', 'not_working', 'not_tested'];
    cards.push(h('section', { class: 'card' },
      h('div', { class: 'card-head' }, h('h2', null, 'Condition'), on('faults') ? h('a', { href: L('/faults'), 'data-link': true }, 'Faults & repairs') : null),
      h('ul', { class: 'cond-list' }, order.filter((k) => d.by_condition[k]).map((k) => h('li', null,
        h('span', { class: 'cond-dot ' + k }), h('a', { href: L(`/items?condition=${k}`), 'data-link': true }, state.meta.conditions[k]),
        h('b', null, fmtQty(d.by_condition[k])),
        h('span', { class: 'muted small' }, Math.round((100 * d.by_condition[k]) / d.assets) + '%'))))));
  }
  if (stockItems > 0) {
    cards.push(h('section', { class: 'card' },
      h('div', { class: 'card-head' }, h('h2', null, 'Running low'), d.low_count > d.low.length ? h('a', { href: L('/items?low=1'), 'data-link': true }, 'See all') : null),
      d.low.length === 0
        ? h('p', { class: 'muted pad' }, 'Nothing is below its reorder level.')
        : h('table', { class: 'table' }, h('tbody', null, d.low.map((x) => h('tr', null,
          h('td', null, h('a', { href: L(`/items/${x.id}`), 'data-link': true }, x.name), x.sku ? h('div', { class: 'muted small' }, x.sku) : null),
          h('td', { class: 'num' }, h('span', { class: 'qty ' + (x.qty <= 0 ? 'out' : 'low') }, fmtQty(x.qty)), ' ', h('span', { class: 'muted small' }, x.unit)),
          h('td', { class: 'num muted small' }, 'reorder at ', fmtQty(x.reorder_level))))))));
  }
  cards.push(h('section', { class: 'card' },
    h('div', { class: 'card-head' }, h('h2', null, 'Recent changes'), h('a', { href: L('/history'), 'data-link': true }, 'All history')),
    d.recent.length === 0 ? h('p', { class: 'muted pad' }, 'Nothing yet.') :
      h('ul', { class: 'feed' }, d.recent.map((m) => h('li', null,
        h('span', { class: 'dot ' + m.type }),
        h('div', null,
          h('div', null, h('b', null, MOVE_LABEL[m.type] || m.type), ' ', m.type === 'status' ? null : [moveQty(m), ' '], h('a', { href: L(`/items/${m.item_id}`), 'data-link': true }, m.item_name), placeText(m),
            m.type === 'status' && m.note ? h('span', { class: 'muted' }, ': ' + m.note) : null),
          h('div', { class: 'muted small' }, (m.user || 'Someone') + ' · ' + timeAgo(m.created_at) + (m.approved_by ? ' · approved by ' + m.approved_by : ''))))))));
  page.append(h('div', { class: 'grid2 top' }, cards));
}

function bar(c, max) {
  const w = (n) => `width:${(100 * n) / max}%`;
  return h('div', { class: 'bar', title: `${c.total - c.faulty} OK, ${c.faulty} faulty` },
    h('span', { class: 'ok', style: w(c.total - c.faulty) }), h('span', { class: 'bad', style: w(c.faulty) }));
}

export function moveQty(m) {
  if (m.type === 'status') return h('span');
  const sign = m.type === 'issue' ? '−' : m.type === 'transfer' ? '' : m.qty < 0 ? '−' : '+';
  return h('span', { class: 'mono' }, sign + fmtQty(Math.abs(m.qty)) + ' ' + m.unit);
}

export function placeText(m) {
  if (m.type === 'transfer') return ` from ${m.from || '–'} to ${m.to || '–'}`;
  if (m.from) return ` from ${m.from}`;
  if (m.to) return ` at ${m.to}`;
  return '';
}

function quickActions() {
  const b = [];
  if (on('faults') && can('tickets.create') && !can('tickets.manage')) b.push(h('a', { class: 'btn', href: L('/faults?new=1'), 'data-link': true }, icon('alert'), 'Report a fault'));
  if (level('stock.receive') !== 'none') b.push(h('a', { class: 'btn', href: L('/stock/receive'), 'data-link': true }, icon('in'), 'Receive'));
  if (level('stock.issue') !== 'none') b.push(h('a', { class: 'btn', href: L('/stock/issue'), 'data-link': true }, icon('out'), 'Take out'));
  if (level('items.create') !== 'none') b.push(h('a', { class: 'btn primary', href: L('/items/new'), 'data-link': true }, icon('plus'), 'Add item'));
  return h('div', { class: 'actions' }, b);
}

export function stat(label, value, sub, href, kind = '') {
  const inner = [h('div', { class: 'stat-label' }, label), h('div', { class: 'stat-value' }, value), sub ? h('div', { class: 'stat-sub' }, sub) : null];
  return href ? h('a', { class: 'stat ' + kind, href, 'data-link': true }, inner) : h('div', { class: 'stat ' + kind }, inner);
}

function step(ic, title, text, href) {
  return h('a', { class: 'step', href, 'data-link': true }, h('div', { class: 'step-icon' }, icon(ic, 22)), h('div', null, h('h3', null, title), h('p', { class: 'muted' }, text)));
}

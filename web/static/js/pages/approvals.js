import { h, clear, icon, timeAgo, fmtDate, toast, emptyState, badge, promptDialog, once } from '../ui.js';
import { api } from '../api.js';
import { isFull, refreshMeta, P, L } from '../app.js';

const STATUS = { pending: ['Waiting', 'warn'], approved: ['Approved', 'ok'], rejected: ['Rejected', 'danger'], cancelled: ['Cancelled', 'gray'] };
const ACTION = {
  'item.create': 'Add item', 'item.update': 'Edit item', 'item.delete': 'Delete item',
  'stock.receive': 'Receive', 'stock.issue': 'Take out', 'stock.transfer': 'Move', 'stock.adjust': 'Count correction', 'data.import': 'Import',
  'asset.assign': 'Assign / status', 'invoice.issue': 'Issue invoice', 'invoice.void': 'Void invoice',
};

export async function render(page, _p, query) {
  const owner = isFull();
  const tab = query.get('tab') || 'pending';
  const list = h('div');
  page.append(
    h('div', { class: 'page-head' }, h('div', null,
      h('h1', null, owner ? 'Approvals' : 'My requests'),
      h('p', { class: 'muted' }, owner
        ? 'Changes your team asked for. Nothing happens to the stock until you approve.'
        : 'Changes you asked for that need a manager\'s approval.'))),
    h('div', { class: 'tabs' },
      [['pending', 'Waiting'], ['', 'All']].map(([k, l]) => h('a', { class: 'tab' + (tab === k || (k === '' && tab === 'all') ? ' active' : ''), href: L('/approvals?tab=' + (k || 'all')), 'data-link': true }, l))),
    list);
  await load();

  async function load() {
    const { requests } = await api.get(P('/requests' + (tab === 'pending' ? '?status=pending' : '')));
    clear(list);
    if (!requests.length) {
      list.append(emptyState('inbox', tab === 'pending' ? 'Nothing waiting' : 'No requests yet', tab === 'pending' && owner ? "When someone on your team makes a change that needs your OK, it shows up here." : null));
      return;
    }
    list.append(h('div', { class: 'requests' }, requests.map(card)));
  }

  function card(r) {
    const [label, kind] = STATUS[r.status] || [r.status, 'gray'];
    const act = async (verb, el) => {
      let note = '';
      if (verb === 'reject') {
        note = await promptDialog('Reject this request?', 'Reason (optional, shown to ' + r.user_name + ')', { ok: 'Reject' });
        if (note === null) return;
      }
      try {
        await api.post(P(`/requests/${r.id}/${verb}`), { note });
        toast(verb === 'approve' ? 'Approved. The change has been made.' : verb === 'reject' ? 'Rejected.' : 'Request cancelled.');
        el?.classList.add('leaving'); // fades while the list reloads
        await refreshMeta();
        await load();
      } catch (e) { el?.classList.remove('leaving'); toast(e.message, 'error'); }
    };
    // One answer per request: the other button waits too.
    let busy = false;
    const actOnce = (verb) => once(async (e) => {
      if (busy) return;
      busy = true;
      try { await act(verb, e.currentTarget.closest('.request')); } finally { busy = false; }
    });
    return h('div', { class: 'card request' },
      h('div', { class: 'request-main' },
        h('div', { class: 'request-top' }, badge(ACTION[r.action] || r.action, 'blue'), badge(label, kind)),
        h('div', { class: 'request-summary' }, r.summary),
        h('div', { class: 'muted small' }, (owner ? r.user_name + ' · ' : '') + 'asked ' + timeAgo(r.created_at),
          r.reviewed_at && r.reviewer ? ` · ${label.toLowerCase()} by ${r.reviewer} ${fmtDate(r.reviewed_at)}` : ''),
        r.review_note ? h('div', { class: 'review-note' }, '“', r.review_note, '”') : null),
      r.status === 'pending' ? h('div', { class: 'btn-row' },
        owner ? [
          h('button', { class: 'btn ghost danger-text', onclick: actOnce('reject') }, 'Reject'),
          h('button', { class: 'btn primary', onclick: actOnce('approve') }, icon('check', 16), 'Approve')]
          : h('button', { class: 'btn ghost', onclick: actOnce('cancel') }, 'Cancel request')) : null);
  }
}

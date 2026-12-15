// The Android app: a QR code to scan from the computer screen, and the page the phone opens.
import { h, clear, icon, toast } from '../ui.js';
import { api } from '../api.js';

const APK = 'https://github.com/Lonewolf-Hamza/stockroom/releases/latest/download/Stockroom-android.apk';

// inApp: this page is showing inside the Stockroom Android app.
export const inApp = () => !!window.StockroomAndroid;

// Phone app page, for everyone who is signed in.
export async function render(page) {
  page.append(h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'Phone app'),
    h('p', { class: 'muted' }, 'Stockroom for Android phones and tablets. It shows the same inventory as here, live: what you change on the phone is here at once, and the other way round.'))));

  if (inApp()) {
    page.append(h('div', { class: 'card' }, h('h2', null, "You're using the app"),
      h('p', null, 'Connected to ', h('span', { class: 'mono' }, location.origin)),
      h('div', { class: 'btn-row' }, h('button', { class: 'btn', onclick: () => window.StockroomAndroid.changeServer() }, 'Connect to a different Stockroom'))));
    return;
  }

  const r = await api.get('/api/phone');
  if (!r.urls.length) {
    page.append(h('div', { class: 'card' },
      h('div', { class: 'notice warn' }, icon('alert'), h('span', null, "Phones can't reach Stockroom on this computer yet.")),
      h('p', null, 'Stockroom is only open to this computer. To let phones connect, open ', h('b', null, 'Stockroom settings'),
        ' from the Start menu and tick "Let others on our network use it too", or install Stockroom on your office server.'),
      h('p', null, 'You can still ', h('a', { href: APK }, 'download the app'), ' now.')));
    return;
  }

  let addr = r.urls[0];
  const img = h('img', { class: 'qr', alt: 'QR code: scan it with your phone camera', width: 240, height: 240 });
  const link = h('div', { class: 'mono small center' });
  const show = () => {
    const target = addr + 'android';
    img.src = '/api/qr?text=' + encodeURIComponent(target);
    link.textContent = target;
  };
  show();
  const choose = r.urls.length > 1 ? h('p', { class: 'small' }, 'This computer has more than one network address. If the phone can\'t open the link, try another: ',
    r.urls.map((u) => h('button', { class: 'btn small', onclick: () => { addr = u; show(); } }, u.replace(/^https?:\/\//, '').replace(/\/$/, '')))) : null;

  page.append(h('div', { class: 'grid2 top phone' },
    h('div', { class: 'card center' }, img, link, choose),
    h('div', { class: 'card' }, h('h2', null, 'Get it on your phone'),
      h('ol', { class: 'steps' },
        h('li', null, 'Connect the phone to the office Wi-Fi (or VPN), the same network as Stockroom.'),
        h('li', null, 'Open the phone\'s camera and point it at the QR code. Tap the link that appears.'),
        h('li', null, 'Tap ', h('b', null, 'Download the app'), ' and install it. Android may ask you to allow installing apps from your browser: allow it for this one app.'),
        h('li', null, 'Back on that page, tap ', h('b', null, 'Open in the app'), '. The app connects to this Stockroom by itself.'),
        h('li', null, 'Sign in with your usual username and password.')),
      h('p', { class: 'muted small' }, 'Everyone sees the same projects and has the same permissions on the phone as here. Without the app, the link also works in the phone\'s browser.'))));
}

// The page a phone opens from the QR code. Works without signing in.
export function renderLanding(root) {
  const server = location.origin + '/';
  const open = 'stockroom://connect?server=' + encodeURIComponent(server);
  clear(root).appendChild(h('div', { class: 'auth' }, h('div', { class: 'auth-card' },
    h('div', { class: 'auth-brand' }, h('div', { class: 'logo' }, icon('box', 22)), h('span', null, 'Stockroom')),
    h('h1', null, 'Stockroom for Android'),
    h('p', { class: 'muted' }, 'Your inventory on your phone, always the same as on the computers.'),
    h('ol', { class: 'steps' },
      h('li', null, h('a', { class: 'btn primary block', href: APK }, icon('download'), 'Download the app'),
        h('div', { class: 'small muted' }, 'Open the downloaded file to install it. If Android asks, allow installing apps from your browser.')),
      h('li', null, h('a', { class: 'btn block', href: open }, 'Open in the app'),
        h('div', { class: 'small muted' }, 'Connects the app to ', h('span', { class: 'mono' }, server), '.')),
      h('li', null, 'Sign in with your usual username and password.')),
    h('p', { class: 'small center' }, h('a', { href: '/login' }, 'Or use Stockroom in this browser')))));
}

// Tell people once that there's a phone app (not inside the app itself).
export function tip() {
  if (inApp() || localStorage.getItem('stockroom.phoneTip')) return;
  localStorage.setItem('stockroom.phoneTip', '1');
  toast('There\'s a Stockroom app for Android phones: see Phone app in the menu.', 'pending');
}

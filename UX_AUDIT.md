# UX audit, 17 December 2026

Branch: `ux-pass-20261217`. This is the audit as written before the work; line numbers are from then.

**Status:** done in commits `be9c5eb` (forms), `85a6000` (quick wins) and `c5b6998` (motion), except:

- Not done: 1.4 (dashboard main button), 1.12 (text beside the sign-out and phone icons), 1.14 (recent items), and everything under "Suggest skipping".
- Partly done: 1.11 (errors that come back from the server are still pop-up messages).

A last round after those three did 1.13, 2.14 and 2.18, and made the Back button ask before dropping what was typed in a dialog.

All paths are under `web/static/`.

- **[Q]** quick fix: a few lines, low risk.
- **[B]** bigger change: touches shared code or several pages.
- **(tested)** seen in a throwaway copy of the app with made-up data, mostly at phone size (390x844). Everything else comes from reading the code.

## Fix these first

| | Problem | Where | Size |
|---|---|---|---|
| A | Add item, counted item: the **Cost** label shows with no box under it, so cost can't be entered. "At location" under Opening stock has the same fault, and the stock goes to the first location. (tested for Cost) | `js/pages/items.js:316,324` and `:327-328`; only `sku` is moved back at `:341` | Q |
| B | One press of Escape closes every open dialog. With a confirm open over the Edit dialog, both closed and the typed changes were lost. (tested) | `js/ui.js:138` | Q |
| C | Clicking outside a dialog closes it and drops what was typed, with no warning. | `js/ui.js:154` | Q |
| D | Invoice lines don't fit a phone. The page slides sideways, the description box is 59px wide and the remove button is cut off. (tested) | `css/app.css:401-404`, `js/pages/invoices.js:141-147` | B |
| E | In dark mode, white text on main and red buttons is hard to read: contrast 2.69 and 2.99, and 2.20 on the menu count badge. The usual minimum is 4.5. (tested) | `css/app.css:27-34,72,108,110` | Q |

## 1. ecommerce-checkout-ux

| # | Finding | Where | Size |
|---|---|---|---|
| 1.1 | Save buttons are far below the fold on phones: y=1163 on Add item, 1223 on New invoice, 1117 on Settings, on an 844px screen. Make the form footer stick to the bottom on phones. (tested) | `css/app.css:173` | Q |
| 1.2 | The invoice total is live, but far from the Save button on phones. Show it in the sticky footer. | `js/pages/invoices.js:105-113` | Q |
| 1.3 | Item page has four equal buttons and no main one. (tested) | `js/pages/items.js:207-221` | Q |
| 1.4 | Dashboard's main button is "Add item", though receiving and taking out are likely the daily jobs. **Your call.** | `js/pages/dashboard.js:10-12` | Q |
| 1.5 | Settings shows three main buttons at once. (tested) | `js/pages/settings.js:54,86,106` | Q |
| 1.6 | Stock forms show "Now at Main: 10 pcs" but not what will be left. Taking out 9999 of 10 gave no hint until the server refused. Show "After this: ..." and warn, without blocking, because projects can allow negative stock. (tested) | `js/pages/stock.js:43-56` | Q |
| 1.7 | Moving stock: From and To can be the same place, with no warning. (tested with one location) | `js/pages/stock.js:33` | Q |
| 1.8 | A search with no match is a dead end: no "Clear filters" button. (tested) | `js/pages/items.js:54-56`, `js/pages/invoices.js:167` | Q |
| 1.9 | Item picker shows nothing while typing when there is no match, and screen readers aren't told which row is selected. | `js/pages/stock.js:119-160` | Q |
| 1.10 | Password match is checked only on submit, with the message at the top or in a toast, not beside the box. | `js/pages/auth.js:61,94,127`, `js/pages/settings.js:121` | Q |
| 1.11 | Other form errors appear only as a toast. Needs an error slot in the shared `field()`. | `js/ui.js:181-185`, `js/pages/items.js:388`, `holder.js:106`, `team.js:133-134` | B |
| 1.12 | Phone-app and sign-out buttons are icons with no visible text. | `js/app.js:276-278` | Q |
| 1.13 | "Reported by" is empty on the Faults page but prefilled from an item page. | `js/pages/faults.js:50` (compare `items.js:269`) | Q |
| 1.14 | No recently used items in the stock picker. Could be kept on the device. | `js/pages/stock.js:119-160` | B |

Not relevant: address autocomplete. It would need an outside service.

## 2. ui-quick-wins

| # | Finding | Where | Size |
|---|---|---|---|
| 2.1 | Going back loses your place. With 144 items loaded and scrolled to 4000, opening one and going back gave 100 rows at the top. (tested) | `js/app.js:168-169,266,366`, `js/pages/items.js:21,51` | B |
| 2.2 | Dialog buttons stay active while saving, so a double click can save twice. | `js/ui.js:139-149` | B |
| 2.3 | Same for saving an invoice and approving a request. | `js/pages/invoices.js:117-131`, `js/pages/approvals.js:39-51` | Q |
| 2.4 | Required text left empty just puts the cursor back, with no message. | `js/ui.js:168-177`, `js/pages/items.js:252-279`, `js/pages/faults.js:45-54` | Q |
| 2.5 | Error toasts vanish after 6 seconds, can't be dismissed, and are announced as ordinary status. | `js/ui.js:126-131` | Q |
| 2.6 | Keyboard focus can leave an open dialog for the page behind. | `js/ui.js:135-159` | Q |
| 2.7 | Small tap targets: icon buttons are 28-30px, and the `.sm` ones smaller. Aim for 40px or more on touch screens. (tested) | `css/app.css:113,116,374` | Q |
| 2.8 | Input text is 14.5px. iPhones zoom the page on focus below 16px. Use 16px on phones. (size tested, not the zoom) | `css/app.css:20-21` | Q |
| 2.9 | Items page opens with the cursor in search, which brings up the keyboard on phones. (focus tested) | `js/pages/items.js:113` | Q |
| 2.10 | On phones the filters are 275px tall and the first item starts at y=524. Put them behind a "Filters" button. (tested) | `js/pages/items.js:95-107` | B |
| 2.11 | Filter chips that are on look the same apart from the checkbox. | `js/pages/items.js:95`, `css/app.css:186-197` | Q |
| 2.12 | Screen readers aren't told the current page or tab, or whether a menu is open. Escape doesn't close the Stockroom switcher. | `js/app.js:211-212,249,280`, `js/pages/approvals.js:23`, `invoices.js:45` | Q |
| 2.13 | Submit on stock forms is greyed out with no reason. Add "Pick an item first". (tested) | `js/pages/stock.js:38,62` | Q |
| 2.14 | Empty pages have no next-step button: items, contacts, faults, employees, places, accounts. | `items.js:54-56`, `invoices.js:288`, `faults.js:23`, `employees.js:21-22`, `places.js:42,108`, `admin.js:42` | Q |
| 2.15 | Invoices says "No invoices yet" even when a search or filter is hiding them. | `js/pages/invoices.js:27-28` | Q |
| 2.16 | Invoice Delete sits between Edit and Issue. Move it to the end. | `js/pages/invoices.js:174-199` | Q |
| 2.17 | Switching off someone's account happens at once. Similar actions ask first. | `js/pages/admin.js:79-80` | Q |
| 2.18 | Saving one Settings card redraws the page and drops unsaved edits in the others. At minimum, warn. | `js/pages/settings.js:49` | B |
| 2.19 | Import has no "Upload, Check, Import" steps, and offers the same template twice. | `js/pages/import.js:12,38,50,158` | Q |
| 2.20 | Text lines run up to 938px. Cap at about 65 characters. (tested) | `css/app.css:45,95,249` | Q |
| 2.21 | Dashboard numbers stack in one column on phones. Two would halve the scrolling. (tested) | `css/app.css:131` | Q |
| 2.22 | "Copied." shows even if the copy failed. The browser's copy feature is unavailable on plain `http` network addresses. | `js/pages/team.js:161` | Q |
| 2.23 | Changing a permission redraws the grid, so keyboard users lose their place. | `js/pages/team.js:77-80` | Q |
| 2.24 | Some labels aren't tied to their box, so clicking them does nothing. | `items.js:391`, `stock.js:101`, `invoices.js:138` | Q |
| 2.25 | History shows at most 300 movements and doesn't say so. | `js/pages/history.js:24` | Q |

## 3. ux-motion-principles

This is a work tool used all day, so I suggest little motion, all of it short.

| # | Finding | Where | Size |
|---|---|---|---|
| 3.1 | The "reduce motion" system setting is ignored. Do this before adding any motion. | `css/app.css` (no rule anywhere) | Q |
| 3.2 | Buttons, links and chips have no press feedback, and hover changes snap. | `css/app.css`, `.btn`, `.nav-link`, `.seg-btn`, `.chip` | Q |
| 3.3 | Dialogs: the backdrop fades in, but the box just appears, and both vanish on close. Add a short rise (about 160ms) and a faster exit. | `css/app.css:312`, `js/ui.js:135-159` | Q |
| 3.4 | Phone menu slides, but the dimming behind it snaps. Fade it and use ease-out. | `css/app.css:84,86` | Q |
| 3.5 | The loading spinner flashes on every page change, even fast ones. Show it only after about 150ms. | `js/ui.js:202`, `js/app.js:168-169` | Q |
| 3.6 | An approved or rejected request just disappears. Fade the card out. | `js/pages/approvals.js:39-51` | Q |
| 3.7 | After a stock change, the new quantity isn't pointed out. One brief highlight. | `js/pages/stock.js:43-56` | Q |
| 3.8 | Opening an employee waits on the server with no sign that the click worked. | `js/pages/employees.js:33` | Q |

Leave without motion: tables, search results, the item picker, page changes. They're used too often.

## Suggest skipping

- **Typo-tolerant search.** It happens on the server (`internal/app/items.go:174-177`), which is off limits here.
- **Default currency.** New projects in Admin always start as PKR (`js/pages/admin.js:25`), while first-time setup guesses it (`js/pages/auth.js:110`). Changing it changes data defaults.
- **Holder filter** picks the first match by itself (`js/pages/holder.js:37-41`). Easy to miss, but changing it changes behaviour.

## Already good, leave alone

Labels above fields, text beside menu icons, in-page confirms for most destructive actions, live invoice totals, remembered location, and the reason given when Import is disabled.

## Plan after your OK

Quick fixes first, then bigger ones, with one commit per skill. A to E go in with the skill they fit: A and D in the first commit, B, C and E in the second. Then `go test ./...` (not run yet) and a recheck at phone and desktop size, in light and dark. Light mode hasn't been looked at on screen so far; only its contrast was calculated.

## Questions for you

1. OK to do everything except "Suggest skipping", or should I leave any out?
2. Dashboard main button (1.4): keep "Add item", or make it "Take out stock" or "Receive stock"?
3. B, C, 2.1, 2.2 and 2.17 change how the interface responds, though not data or server calls. Is that within your "don't change behavior" rule?

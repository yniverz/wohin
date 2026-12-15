// wohin – web UI. Plain JS, no build step. User text goes through textContent only (strict CSP, no innerHTML).
'use strict';

// ---------- i18n (German if the browser prefers it, else English)
// language: the setting in Settings (stored in this browser), else the browser's
const DE = (localStorage.getItem('wohin.lang') || navigator.language || '').toLowerCase().startsWith('de');
const T = {
  search: ['Suchen … (Name, Code, Kategorie)', 'Search … (name, code, category)'],
  labels: ['Etiketten', 'Labels'], settings: ['Einstellungen', 'Settings'], close: ['Schließen', 'Close'],
  site: ['Standort', 'Site'], place: ['Ort', 'Place'], box: ['Kiste', 'Box'], item: ['Gegenstand', 'Item'],
  sites: ['Standorte', 'Sites'], newSite: ['Standort anlegen', 'Add site'], recent: ['Zuletzt geändert', 'Recent changes'],
  noSites: ['Noch nichts da. Leg zuerst einen Standort an – z. B. deine Wohnung.', 'Nothing here yet. Start with a site – e.g. your home.'],
  results: ['Treffer', 'results'], nothing: ['Nichts gefunden.', 'Nothing found.'], similar: ['ähnlich geschrieben', 'similar spelling'],
  contents: ['Inhalt', 'Contents'], empty: ['Leer.', 'Empty.'], photos: ['Fotos', 'Photos'], history: ['Verlauf', 'History'],
  add: ['Hinzufügen', 'Add'], edit: ['Bearbeiten', 'Edit'], move: ['Verschieben', 'Move'], photo: ['Foto', 'Photo'],
  label: ['Etikett', 'Label'], del: ['Löschen', 'Delete'], save: ['Speichern', 'Save'], saveMore: ['Speichern & noch eins', 'Save & add another'],
  cancel: ['Abbrechen', 'Cancel'], name: ['Name', 'Name'], code: ['Code', 'Code'], category: ['Kategorie', 'Category'],
  tags: ['Tags (mit Komma getrennt)', 'Tags (comma separated)'], quantity: ['Menge', 'Quantity'], unit: ['Einheit', 'Unit'],
  counted: ['Wird gezählt (z. B. Schrauben, Batterien)', 'Counted (e.g. screws, batteries)'],
  qtyMode: ['Menge', 'Amount'], qmSingle: ['Einzelstück', 'Single thing'], qmCounted: ['Gezählt (z. B. Schrauben, Batterien)', 'Counted (e.g. screws, batteries)'],
  qmMany: ['Viele – nicht gezählt (z. B. Kabel in einer Kabelkiste)', 'Many – not counted (e.g. cables in a cable box)'], many: ['viele', 'many'],
  manyHint: ['Lose Ware: es sind welche da, niemand zählt. Einfach eins nehmen – das wird nicht erfasst.', 'Loose stock: there are some, nobody counts. Just take one – that is not tracked.'],
  description: ['Was gehört hier hinein?', 'What belongs here?'], descItem: ['Beschreibung', 'Description'], notes: ['Notizen', 'Notes'],
  props: ['Eigenschaften', 'Properties'], addProp: ['Eigenschaft hinzufügen', 'Add property'], key: ['z. B. Länge', 'e.g. length'],
  value: ['z. B. 2 m', 'e.g. 2 m'], where: ['Wo?', 'Where?'], choose: ['Auswählen', 'Choose'],
  noParent: ['Noch kein Ort gewählt', 'No place chosen yet'], suggestions: ['Wohin damit? Hier liegt Ähnliches:', 'Where to? Similar things are here:'],
  autoCode: ['Automatischer Code', 'Automatic code'], ownCode: ['Eigene Beschriftung, z. B. 12 oder K3 (leer = automatisch)', 'Own marking, e.g. 12 or K3 (empty = automatic)'],
  codeOpt: ['Code (optional, z. B. die Nummer auf der Kiste)', 'Code (optional, e.g. the number on the box)'],
  newOf: ['Neu: ', 'New: '], editOf: ['Bearbeiten: ', 'Edit: '], moveTo: ['Verschieben nach …', 'Move to …'],
  filter: ['Filtern …', 'Filter …'], byCode: ['… oder Code eingeben', '… or enter a code'], go: ['Los', 'Go'],
  confirmDel: ['Wirklich löschen?', 'Really delete?'], deleted: ['Gelöscht', 'Deleted'], saved: ['Gespeichert', 'Saved'], moved: ['Verschoben', 'Moved'],
  noCode: ['Hat noch keinen Code.', 'Has no code yet.'], giveCode: ['Code vergeben', 'Assign code'], png: ['PNG laden', 'Download PNG'],
  lbx: ['P-touch (.lbx)', 'P-touch (.lbx)'], toQueue: ['Zur Etikettenliste', 'Add to label list'], inQueue: ['Auf der Etikettenliste', 'On the label list'],
  queueEmpty: ['Die Etikettenliste ist leer. Öffne eine Kiste und tippe auf „Etikett“.', 'The label list is empty. Open a box and tap "Label".'],
  allLbx: ['Alle auf ein Band (.lbx)', 'All on one tape (.lbx)'], clear: ['Liste leeren', 'Clear list'], remove: ['Entfernen', 'Remove'],
  labelHint: ['PNG: in P-touch Editor über Einfügen → Bild, Höhe aufs Band skalieren. .lbx: direkt öffnen (experimentell – Vorschau prüfen). Für 24-mm-Band.', 'PNG: insert in P-touch Editor (Insert → Picture), scale to the tape. .lbx: open directly (experimental – check the preview). For 24 mm tape.'],
  aliases: ['Weitere Codes', 'Extra codes'], addAlias: ['Code verknüpfen', 'Link code'], aliasPh: ['z. B. Barcode oder alte Nummer', 'e.g. a barcode or an old number'],
  scan: ['Scannen', 'Scan'], scanNo: ['Scannen geht in diesem Browser nicht – Code eintippen. QR-Etiketten von wohin öffnet die Kamera-App direkt.', 'This browser cannot scan – type the code. The camera app opens wohin QR labels directly.'],
  unknownCode: ['Unbekannter Code', 'Unknown code'], unknownText: ['ist noch keinem Eintrag zugeordnet.', 'is not assigned to any entry yet.'],
  newBoxCode: ['Neue Kiste mit diesem Code', 'New box with this code'], assignCode: ['Einem vorhandenen Eintrag zuordnen', 'Assign to an existing entry'],
  mcp: ['Claude (MCP)', 'Claude (MCP)'], mcpText: ['Als Connector in claude.ai (Einstellungen → Connectors → eigenen hinzufügen) oder in Claude Code (claude mcp add --transport http wohin <URL>) eintragen. Beim Verbinden fragt wohin nach deiner Erlaubnis.', 'Add as a custom connector in claude.ai (Settings → Connectors) or in Claude Code (claude mcp add --transport http wohin <URL>). wohin asks for your consent when connecting.'],
  clients: ['Verbundene Clients', 'Connected clients'], noClients: ['Noch keine.', 'None yet.'], revoke: ['Trennen', 'Disconnect'], lastUsed: ['zuletzt', 'last used'],
  backup: ['Sicherung', 'Backup'], exportJson: ['Alles als JSON exportieren', 'Export everything as JSON'], exportHint: ['Fotos liegen im Datenordner (photos/).', 'Photos are in the data folder (photos/).'],
  tokens: ['API-Tokens', 'API tokens'], tokensText: ['Für Programme ohne Anmeldung (z. B. ein Agent): Header „Authorization: Bearer <Token>“ an die MCP-Adresse. Nur für MCP, nicht für diese Oberfläche.', 'For programs without sign-in (e.g. an agent): send "Authorization: Bearer <token>" to the MCP address. MCP only, not this UI.'],
  noTokens: ['Keine.', 'None.'], tokName: ['Name, z. B. Agent', 'Name, e.g. agent'], scopeRead: ['nur lesen', 'read only'], scopeWrite: ['lesen + ändern', 'read + write'],
  expNever: ['läuft nie ab', 'never expires'], expDays: ['Tage', 'days'], createTok: ['Token erstellen', 'Create token'],
  tokOnce: ['Nur jetzt sichtbar – kopiere ihn jetzt. wohin speichert nur einen Hash.', 'Shown only now – copy it. wohin stores only a hash.'],
  expires: ['läuft ab', 'expires'], never: ['nie', 'never'], created: ['erstellt', 'created'],
  ports: ['Anschlüsse', 'Ports'], addPort: ['Anschluss hinzufügen', 'Add port'], standard: ['Standard, z. B. USB-C, AA, E27', 'Standard, e.g. USB-C, AA, E27'], alsoCalled: ['auch', 'also'],
  usedTimes: ['%n× verwendet', 'used %n×'], notUsedYet: ['noch nicht verwendet', 'not used yet'],
  plug: ['Stecker', 'plug'], socket: ['Buchse', 'socket'], neutral: ['neutral', 'neutral'], count: ['Anzahl', 'Count'],
  portsHint: ['Stecker = steckt in etwas (auch Batterie, Bit, Außengewinde) · Buchse = nimmt etwas auf (Batteriefach, Schraubenkopf, Innengewinde) · neutral = zwittrig', 'plug = goes into something (also a battery, bit, external thread) · socket = takes something (battery compartment, screw head, internal thread) · neutral = genderless'],
  whatFits: ['Was passt?', 'What fits?'], fitsNone: ['Nichts im Bestand.', 'Nothing in the inventory.'], connect: ['Verbinden', 'Connect'],
  connectHint: ['Welche Kabel und Adapter verbinden, was du hast, mit dem, was du brauchst? Beispiel: Laptop hat eine USB-C-Buchse, Monitor eine HDMI-Buchse.', 'Which cables and adapters connect what you have with what you need? Example: laptop has a USB-C socket, monitor has an HDMI socket.'],
  from: ['Von (was du hast)', 'From (what you have)'], to: ['Nach (was du brauchst)', 'To (what you need)'], preferSite: ['Teile bevorzugt aus', 'Prefer pieces from'], anySite: ['egal wo', 'anywhere'],
  find: ['Suchen', 'Search'], resultsTitle: ['Ergebnis', 'Result'], noChain: ['Keine Kette aus deinen Sachen gefunden (bis 4 Teile).', 'No chain of your things found (up to 4 pieces).'], direct: ['Passt direkt – nichts dazwischen nötig.', 'Fits directly – nothing needed in between.'],
  option: ['Möglichkeit', 'Option'], pieces: ['Teile', 'pieces'], otherSite: ['an anderem Standort', 'at another site'], via: ['rein', 'in'], out: ['raus', 'out'],
  inUse: ['in Benutzung', 'in use'], inUseBtn: ['In Benutzung…', 'In use…'], inUseOff: ['Nicht mehr in Benutzung', 'No longer in use'],
  inUseNote: ['Wofür? (optional, z. B. Home-Server im Wohnzimmer)', 'What for? (optional, e.g. home server in the living room)'],
  lend: ['Ausleihen…', 'Lend…'], lendTo: ['An wen? (oder „ich“)', 'To whom? (or "me")'], me: ['ich', 'me'], dueDate: ['Zurück bis (optional)', 'Back by (optional)'],
  lendNote: ['Notiz (optional)', 'Note (optional)'], giveBack: ['Zurückgeben', 'Return'], lentTo: ['an', 'to'], until: ['bis', 'until'], sinceW: ['seit', 'since'],
  overdue: ['überfällig', 'overdue'], away: ['Unterwegs', 'Out'], avail: ['verfügbar', 'available'], busyHint: ['belegt', 'busy'],
  direct: ['Standort ist selbst ein Ort (z. B. Auto): Kisten und Gegenstände direkt hinein, ohne Orte', 'The site is itself one place (e.g. a car): boxes and items go straight in, no places'],
  whatIsIt: ['Was ist es?', 'What is it?'], typePh: ['Tippen zum Suchen – Name, Beschreibung, Eigenschaft …', 'Type to search – name, description, property …'],
  newTypeNamed: ['Neuer Typ', 'New type'], labelPh: ['Bezeichnung (optional), z. B. Home-Server', 'Label (optional), e.g. home server'],
  typeT: ['Typ', 'Type'], types: ['Typen', 'Types'], viewType: ['Typ ansehen', 'View type'], editType: ['Typ bearbeiten', 'Edit type'],
  addInstance: ['Noch eins davon', 'Add another of these'], instances: ['Exemplare', 'Items'], sharedHint: ['Gilt für alle Exemplare dieses Typs.', 'Applies to every item of this type.'],
  typeFields: ['Angaben zum neuen Typ (für alle Exemplare)', 'About the new type (shared by all its items)'], noInstances: ['Noch keine Exemplare.', 'No items yet.'],
  allTypes: ['Alle Typen', 'All types'], typeCount: ['Typen', 'types'],
  itemsP: ['Gegenstände', 'items'], boxesP: ['Kisten', 'boxes'], placesP: ['Orte', 'places'], withMe: ['bei mir', 'with me'],
  more: ['Mehr…', 'More…'], withMeProject: ['Bei mir / unterwegs', 'With me / on the go'], projects: ['Projekte', 'Projects'], project: ['Projekt', 'Project'], noProject: ['ohne Projekt', 'no project'],
  newProject: ['+ Neues Projekt…', '+ New project…'], projectName: ['Name des Projekts', 'Project name'], takeAlong: ['Mitnehmen', 'Take along'],
  endUse: ['Beenden', 'End'], forProject: ['für', 'for'], usedNow: ['Jetzt dafür in Benutzung', 'In use for it now'], usedBefore: ['Früher dafür benutzt', 'Used for it before'],
  finishProject: ['Abschließen', 'Finish'], finishRelease: ['Abschließen und Sachen freigeben', 'Finish and release the things'], finishKeep: ['Nur abschließen', 'Only finish'],
  finishQ: ['Sollen die Sachen dieses Projekts danach wieder frei sein (nicht mehr in Benutzung)?', 'Should its things be free again afterwards (no longer in use)?'],
  reopen: ['Wieder öffnen', 'Reopen'], finished: ['abgeschlossen', 'finished'], active: ['aktiv', 'active'], showFinished: ['Abgeschlossene zeigen', 'Show finished'],
  lentOut: ['Verliehen', 'Lent out'], nothingUsed: ['Nichts.', 'Nothing.'], descriptionOpt: ['Beschreibung (optional)', 'Description (optional)'], builtinHint: ['Eingebaut: für alles, was du gerade dabei hast.', 'Built in: for whatever you have with you.'], inUseNow: ['Ist schon in Benutzung', 'Already in use'], viaItem: ['gefunden über Exemplar', 'found via item'],
  copy: ['Kopieren', 'Copy'], copied: ['Kopiert', 'Copied'], uploading: ['lädt hoch …', 'uploading …'], fileTooBig: ['Datei zu groß (max. 30 MB)', 'File too large (max 30 MB)'],
  photoDel: ['Foto löschen', 'Delete photo'], photoDelQ: ['Dieses Foto löschen?', 'Delete this photo?'], photoDeleted: ['Foto gelöscht', 'Photo deleted'],
  cover: ['Als Titelbild', 'Make cover'], here: ['Hier hinein', 'Put here'], top: ['Ganz oben', 'Top level'], changeKind: ['Art', 'Kind'],
  notCounted: ['–', '–'], items: ['Dinge', 'things'], inside: ['drin', 'inside'], loading: ['Lädt …', 'Loading …'], version: ['Version', 'Version'],
  createdEv: ['angelegt', 'created'], editedEv: ['geändert', 'edited'], movedEv: ['verschoben', 'moved'], quantityEv: ['Menge', 'quantity'],
  newAccessory: ['+ Neues', '+ New'], createdX: ['„%s“ angelegt', '"%s" added'], open: ['Öffnen', 'Open'], moveSome: ['Teil woandershin…', 'Move some…'], moveSomeT: ['Woandershin', 'Move some'],
  pickPlace: ['Ort wählen…', 'Choose place…'], inUseRightAway: ['Gleich in Benutzung', 'In use right away'],
  movedSome: ['%n → %p', '%n → %p'], mergedInto: ['zum Bestand dort dazu', 'added to the stock there'], newThere: ['neu dort angelegt', 'new entry there'],
  emptyDelQ: ['„%s“ ist jetzt leer (0). Den leeren Eintrag löschen?', '"%s" is empty now (0). Delete the empty entry?'],
  moveSomeHint: ['Nur freie Stück (nicht in Benutzung oder verliehen). Am Ziel kommen sie zu einem gleichen Eintrag dazu, sonst entsteht ein neuer.', 'Only free pieces (not in use or lent). At the target they join a matching entry, or a new one is made.'], yes: ['Ja', 'Yes'], no: ['Nein', 'No'],
  joinUseQ: ['„%m“ ist in Benutzung%p. „%a“ auch?', '"%m" is in use%p. "%a" too?'],
  joinLoanQ: ['„%m“ ist verliehen (%h). „%a“ mitverleihen?', '"%m" is lent (%h). Lend "%a" along?'],
  mainUsedNotAcc: ['Gerät ist in Benutzung%p, dieses Zubehör nicht.', 'The item is in use%p, this accessory is not.'],
  mainLentNotAcc: ['Gerät ist verliehen (%h), dieses Zubehör nicht.', 'The item is lent (%h), this accessory is not.'],
  notInUseToo: ['nicht in Benutzung', 'not in use'], notLentToo: ['nicht mitverliehen', 'not lent along'],
  putElsewhereKeep: ['Woanders hinlegen…', 'Put elsewhere…'], detachHere: ['Lösen – bleibt hier', 'Detach – stays here'],
  detachElsewhere: ['Lösen und woanders hin…', 'Detach and put elsewhere…'],
  takeOutQ2: ['Woanders hinlegen: gehört weiterhin dazu, das Gerät zeigt, wo es liegt. Lösen: gehört nicht mehr dazu.', 'Put elsewhere: it still belongs to the item, which shows where it is. Detach: it no longer belongs to it.'], belongsOpt: ['Gehört zu (optional) – z. B. das Gerät zu einem Kabel', 'Belongs to (optional) – e.g. the device of a cable'],
  noMain: ['zu nichts', 'nothing'], whereMain: ['Dort, wo es dazugehört', 'Where the item it belongs to is'],
  accessories: ['Zubehör', 'Accessories'], addAccessory: ['+ Vorhandenes', '+ Existing'], belongsTo: ['Gehört zu', 'Belongs to'], belongsToBtn: ['Gehört zu…', 'Belongs to…'],
  attachedNow: ['dabei', 'with it'], takenOut: ['herausgenommen', 'taken out'], elsewhere: ['woanders', 'elsewhere'], takeOut: ['Herausnehmen', 'Take out'],
  putBack: ['Zurücklegen', 'Put back'], detach: ['Lösen', 'Detach'], keepLink: ['Gehört weiterhin dazu', 'Still belongs to it'],
  stayHere: ['Hier lassen', 'Leave it here'], putElsewhere: ['Woanders hin…', 'Put elsewhere…'], withAccessories: ['mit Zubehör', 'with accessories'],
  pickMain: ['Zu welchem Gegenstand gehört es?', 'Which item does it belong to?'], pickAccessory: ['Welcher Gegenstand gehört dazu?', 'Which item belongs to it?'],
  searchItems: ['Gegenstand suchen …', 'Search an item …'], accHint: ['Zubehör liegt dort, wo der Gegenstand liegt, und wandert mit. Herausgenommenes bleibt hier aufgeführt.', 'Accessories sit where the item sits and move with it. Taken-out ones stay listed here.'],
  moveTakesOut: ['nimmt es aus der Gruppe heraus', 'takes it out of its group'], notAlong: ['Nicht mitgenommen', 'Not along'], along: ['Mit dabei', 'Along'],
  takeOutQ: ['Wohin kommt es? Du kannst es später wieder zurücklegen.', 'Where does it go? You can put it back later.'],
  attachedEv: ['gehört jetzt zu', 'attached'], accessoryEv: ['Zubehör', 'accessory'], 'taken outEv': ['herausgenommen', 'taken out'], detachedEv: ['gelöst', 'detached'],
  deletedEv: ['gelöscht', 'deleted'], in_useEv: ['', ''], lentEv: ['ausgeliehen', 'lent'], returnedEv: ['zurück', 'returned'], photoEv: ['Foto', 'photo'], codeEv: ['Code', 'code'], back: ['Zurück', 'Back'],
  mergedEv: ['zusammengelegt', 'merged'],
  bag: ['Rucksack', 'Bag'], packBag: ['Rucksack packen', 'Pack the bag'], toBag: ['In den Rucksack', 'Into the bag'], inBagShort: ['im Rucksack', 'in the bag'],
  bagStartT: ['Rucksack packen', 'Pack the bag'], bagStartHint: ['Was du einpackst, ist danach wirklich im Rucksack – nicht mehr an seinem Platz. Am Ende packst du alles auf einmal aus, an einen Ort und für ein Projekt, oder legst es zurück.', 'What you pack is then really in the bag – no longer at its place. At the end you unpack everything at once, to one place and for a project, or put it back.'],
  bagFor: ['für', 'for'], startPacking: ['Packen starten', 'Start packing'], bagThings: ['Sachen', 'things'], bagOpen: ['Öffnen', 'Open'],
  bagEmpty: ['Der Rucksack ist leer. Such Sachen oder öffne Kisten und Orte – überall gibt es jetzt „In den Rucksack“.', 'The bag is empty. Search for things or open boxes and places – everywhere there is "Into the bag" now.'],
  cameFrom: ['aus', 'from'], unknownFrom: ['Herkunft unbekannt', 'origin unknown'], putBackOne: ['Zurücklegen', 'Put back'],
  unpackSel: ['Auswahl auspacken…', 'Unpack selection…'], unpackAll: ['Auspacken…', 'Unpack…'], returnAll: ['Alles zurücklegen', 'Put everything back'],
  endPacking: ['Packen beenden', 'Stop packing'], changeProject: ['Projekt ändern', 'Change project'],
  unpackT: ['Auspacken', 'Unpack'], unpackTo: ['Wohin?', 'Where to?'], pickPlaceBtn: ['Ort wählen…', 'Choose place…'], newPlaceBtn: ['Neuer Ort…', 'New place…'],
  newPlaceName: ['Name des neuen Ortes, z. B. Bühne links', 'Name of the new place, e.g. stage left'], newPlaceIn: ['in Standort', 'in site'],
  pickSite: ['In welchem Standort?', 'In which site?'], unpackGo: ['Auspacken', 'Unpack'], unpackProjectHint: ['Gegenstände werden für das Projekt als „in Benutzung“ markiert.', 'Items are marked "in use" for the project.'],
  noPlaceYet: ['Noch kein Ort gewählt', 'No place chosen yet'], unpacked: ['Ausgepackt', 'Unpacked'], putBackDone: ['Zurückgelegt', 'Put back'],
  notDone: ['Nicht erledigt', 'Not done'], bagClosed: ['Rucksack ist leer – Packen beendet.', 'The bag is empty – packing ended.'],
  inBagNow: ['Im Rucksack', 'In the bag'], addedToBag: ['In den Rucksack', 'Into the bag'], howManyBag: ['Wie viele kommen in den Rucksack?', 'How many go into the bag?'],
  busyBagQ: ['ist gerade in Benutzung oder verliehen. Trotzdem einpacken? (Das bleibt so.)', 'is in use or lent right now. Pack it anyway? (That stays as it is.)'],
  returnAllQ: ['Alles im Rucksack an seinen alten Platz zurücklegen?', 'Put everything in the bag back where it came from?'], goesAlong: ['kommt mit', 'comes along'],
  withProject: ['mit Projekt', 'with project'],
  optional: ['optional', 'optional'],
  photoSugBusy: ['Schaue mir das Foto an …', 'Looking at the photo …'], photoSugName: ['Vorschlag', 'Suggestion'],
  photoSugType: ['Hast du schon', 'You already have'], photoSugNone: ['Kein Vorschlag', 'No suggestion'], take: ['Übernehmen', 'Use'],
  photoSugHave: ['vorhanden', 'in stock'], photoSugPorts: ['Anschlüsse', 'Ports'], portsAdded: ['Anschlüsse eingetragen', 'Ports added'],
};
const t = (k) => (T[k] ? T[k][DE ? 0 : 1] : k);
const KIND = { site: 'site', place: 'place', box: 'box', item: 'item' };
// nesting rules (same as the server): what may sit directly inside what
const PARENTS = { place: ['site'], box: ['place', 'box'], item: ['place', 'box'] };
const allowedIn = (child, parent, parentDirect) => (PARENTS[child] || []).includes(parent) || (parent === 'site' && !!parentDirect && (child === 'box' || child === 'item'));

// ---------- DOM helpers
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k === 'text') el.textContent = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'value') el.value = v;
    else if (v === true) el.setAttribute(k, '');
    else el.setAttribute(k, v);
  }
  for (const c of kids.flat()) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}
const $ = (id) => document.getElementById(id);
const view = () => $('view');

function toast(msg, bad, link) {
  const el = h('div', { class: 'toast' + (bad ? ' err' : ''), text: msg });
  if (link) el.append(' ', h('a', { href: link.href, text: link.text, onclick: () => el.remove() }));
  $('toasts').append(el);
  setTimeout(() => el.remove(), bad ? 6000 : link ? 5000 : 2500);
}

// highlight: an entry to scroll into view and flash once on the next page (a new item in its place)
let highlightId = 0;
function showHighlight() {
  if (!highlightId) return;
  const id = highlightId;
  highlightId = 0;
  const row = document.querySelector(`#view a.li[href="#/e/${id}"]`);
  if (!row) return;
  row.scrollIntoView({ block: 'center' });
  row.classList.add('flash');
  setTimeout(() => row.classList.remove('flash'), 2400);
}

// ---------- busy buttons: a button whose click sends a request shows a spinner, and the other buttons of its dialog /
// panel are disabled until it is done – nothing is sent twice. On an error they come back (the caller shows the
// error); on success they stay off until the page changes (or, if it doesn't, a moment after the last request – a
// follow-up request of the same action, like the photo uploads after a create, keeps them off).
const clicks = []; // recent user gestures: { el, t }
let busyBtn = null, busyCount = 0, busyHold = 0, busyLocked = [];
function noteGesture(el) { clicks.unshift({ el, t: Date.now() }); clicks.length = Math.min(clicks.length, 4); }
document.addEventListener('click', (ev) => {
  const b = ev.target.closest('button, a.btn, .li.pick');
  if (b) noteGesture(b);
}, true);
document.addEventListener('keydown', (ev) => {
  if (ev.key !== 'Enter' || !ev.target.closest) return;
  const box = ev.target.closest('dialog, .panel');
  if (!box || !/^(INPUT|SELECT)$/.test(ev.target.tagName)) return;
  if (busyBtn && box.contains(busyBtn)) { ev.preventDefault(); ev.stopPropagation(); return; } // already saving
  const primary = box.querySelector('button.primary');
  if (primary) noteGesture(primary);
}, true);
function actionButton() {
  if (busyBtn && busyBtn.isConnected) return busyBtn;
  const now = Date.now();
  const c = clicks.find((x) => x.el.isConnected && now - x.t < 30000 && x.el.matches('button, a.btn'));
  return c ? c.el : null;
}
function busyStart() {
  const b = actionButton();
  if (!b || b.matches('.icon-btn')) return () => {}; // +/− steps update in place and may be tapped quickly
  clearTimeout(busyHold);
  if (busyBtn !== b) {
    busyRelease();
    busyBtn = b;
    const box = b.closest('dialog, .panel, .statusline, .accrow') || b.parentElement;
    busyLocked = Array.from(box.querySelectorAll('button, a.btn, input, select, textarea, label.filepick')).filter((x) => !x.disabled && !x.classList.contains('is-off'));
    for (const x of busyLocked) { if (x.matches('button, input, select, textarea')) x.disabled = true; else x.classList.add('is-off'); }
    b.classList.add('is-busy');
  }
  busyCount++;
  let done = false;
  return (ok) => {
    if (done) return;
    done = true;
    busyCount = Math.max(0, busyCount - 1);
    if (busyCount) return;
    if (!ok) { busyRelease(); return; }
    busyHold = setTimeout(busyRelease, 700); // still here after a success (nothing navigated): usable again
  };
}
function busyRelease() {
  clearTimeout(busyHold);
  for (const x of busyLocked) { x.disabled = false; x.classList.remove('is-off'); }
  if (busyBtn) busyBtn.classList.remove('is-busy');
  busyBtn = null; busyCount = 0; busyLocked = [];
}

async function api(method, path, body) {
  const opt = { method, headers: { 'X-Wohin': '1' } };
  if (body instanceof FormData) opt.body = body;
  else if (body !== undefined) { opt.body = JSON.stringify(body); opt.headers['Content-Type'] = 'application/json'; }
  const end = method === 'GET' ? () => {} : busyStart();
  let r;
  try { r = await fetch(path, opt); } catch (e) { end(false); throw e; }
  let data = null;
  try { data = await r.json(); } catch (_) { /* not JSON */ }
  end(r.ok);
  if (!r.ok) throw new Error((data && data.error) || r.status + ' ' + r.statusText);
  return data;
}

function fail(e) { toast(e.message || String(e), true); }

function ago(sec) {
  const d = Date.now() / 1000 - sec;
  if (d < 60) return DE ? 'gerade eben' : 'just now';
  if (d < 3600) return Math.floor(d / 60) + ' min';
  if (d < 86400) return Math.floor(d / 3600) + ' h';
  const dt = new Date(sec * 1000);
  return dt.toLocaleDateString(DE ? 'de-DE' : undefined, { day: '2-digit', month: '2-digit', year: '2-digit' });
}

function pathText(path) { return (path || []).map((p) => p.name).join(' › '); }

function crumbs(path) {
  const el = h('div', { class: 'crumbs' }, h('a', { href: '#/', text: t('sites') }));
  (path || []).forEach((p) => {
    el.append(h('span', { class: 'sep', text: '›' }));
    el.append(h('a', { href: '#/e/' + p.id, text: p.name }));
  });
  return el;
}

// "an Max", but "bei mir" when it is checked out to oneself
function holderText(h) { return ['ich', 'me', 'mir'].includes(String(h || '').trim().toLowerCase()) ? t('withMe') : t('lentTo') + ' ' + h; }
function fmtDate(sec) { return new Date(sec * 1000).toLocaleDateString(DE ? 'de-DE' : undefined, { day: '2-digit', month: '2-digit', year: 'numeric' }); }
function fmtDue(d) { const [y, m, dd] = d.split('-'); return DE ? `${dd}.${m}.${y}` : d; }
// status tags of an entry summary: in use, lent (overdue in red)
function statusTags(x) {
  const out = [];
  if (x.in_use) out.push(h('span', { class: 'tag busy', title: x.in_use_note || '', text: t('inUse') + (x.quantity !== null && x.quantity !== undefined && x.used ? ` (${x.used})` : '') }));
  if (x.lent) {
    let txt = holderText(x.lent_to) + (x.quantity !== null && x.quantity !== undefined ? ` (${x.lent})` : '');
    if (x.due) txt += ' · ' + t('until') + ' ' + fmtDue(x.due);
    out.push(h('span', { class: 'tag busy' + (x.overdue ? ' over' : ''), text: txt }));
  }
  return out;
}

function qtyText(e) {
  if (e.bulk) return t('many');
  if (e.quantity === null || e.quantity === undefined) return '';
  return e.quantity + (e.unit ? ' ' + e.unit : '×');
}

function thumb(x) {
  if (x.thumb) return h('img', { class: 'th', src: '/photos/' + x.thumb, alt: '', loading: 'lazy' });
  return h('span', { class: 'th none', text: (t(x.kind) || '?').slice(0, 2).toUpperCase() });
}

function entryRow(x, opts) {
  opts = opts || {};
  const sub = [];
  if (opts.showPath && x.path && x.path.length) sub.push(pathText(x.path));
  if (x.category) sub.push(x.category);
  if (x.children) sub.push(x.children + ' ' + t('inside'));
  if (x.goes_with && !opts.accessory) sub.push(t('belongsTo') + ' ' + x.goes_with_name + (x.attached ? '' : ' (' + t('takenOut') + ')'));
  if (x.accessories) sub.push('+' + x.accessories + ' ' + t('accessories'));
  const st = statusTags(x);
  const side = h('span', { class: 'side' },
    x.fuzzy ? h('span', { class: 'meta', text: t('similar') }) : null,
    qtyText(x) ? h('span', { class: 'meta', text: qtyText(x) }) : null,
    x.code ? h('span', { class: 'codetag', text: x.code }) : null,
    h('span', { class: 'badge', text: t(x.kind) }));
  const attrs = { class: 'li' + (opts.pick ? ' pick' : '') + (opts.accessory ? ' acc' : ''), href: opts.pick ? null : '#/e/' + x.id };
  if (opts.pick) { attrs.onclick = () => opts.pick(x); attrs.role = 'button'; attrs.tabindex = '0'; }
  return h(opts.pick ? 'div' : 'a', attrs, thumb(x),
    h('span', { class: 'main' }, h('span', { class: 'name', text: x.name + (x.label ? ' · ' + x.label : '') }), sub.length ? h('span', { class: 'sub', text: sub.join(' · ') }) : null,
      st.length ? h('span', { class: 'status' }, st) : null),
    side);
}

// rows of a place's contents: attached accessories right under their main item
function childRows(children) {
  const ids = new Set(children.map((x) => x.id));
  const under = {};
  const nested = (x) => x.goes_with && x.attached && ids.has(x.goes_with);
  for (const x of children) if (nested(x)) (under[x.goes_with] = under[x.goes_with] || []).push(x);
  const out = [];
  const add = (x, depth) => {
    const row = entryRow(x, depth ? { accessory: true } : undefined);
    if (depth > 1) row.style.paddingLeft = (18 + 22 * depth) + 'px';
    out.push(depth ? row : withBagBtn(x, row));
    if (depth < 8) for (const a of under[x.id] || []) add(a, depth + 1);
  };
  for (const x of children) if (!nested(x)) add(x, 0);
  return out;
}

// "Mit dabei: …" / "Nicht mitgenommen: …" after taking along / using / lending with accessories
function alongToast(r) {
  if (r && r.skipped && r.skipped.length) toast(t('notAlong') + ': ' + r.skipped.join('; '), true);
  else if (r && r.along && r.along.length) toast(t('saved') + ' · ' + t('along') + ': ' + r.along.join(', '));
  else toast(t('saved'));
}

// a checkbox "with accessories (cable, …)" for an item that has attached accessories, or null
function accessoryCheck(e) {
  const on = (e.accessories || []).filter((a) => a.attached);
  if (!on.length) return null;
  const box = h('input', { type: 'checkbox', checked: true });
  const el = h('label', { class: 'check field' }, box, ' ' + t('withAccessories') + ' (' + on.map((a) => a.name).join(', ') + ')');
  return { el, value: () => box.checked };
}

// pick an item by searching (for accessories)
// onPick (optional, async) does the work while the dialog is still open: if it throws, the reason shows in the
// dialog and the user can pick another item.
function pickItem(title, exclude, onPick) {
  return new Promise((resolve) => {
    const q = h('input', { type: 'search', placeholder: t('searchItems'), autocomplete: 'off', enterkeyhint: 'search' });
    const list = h('div', { class: 'list' });
    const err = h('div', { class: 'note err', role: 'alert' });
    err.hidden = true;
    let busy = false;
    const choose = async (y) => {
      if (busy) return;
      busy = true;
      err.hidden = true;
      try {
        if (onPick) await onPick(y);
        closeDialog();
        resolve(y);
      } catch (e) {
        if (err.isConnected) { err.textContent = e.message || String(e); err.hidden = false; } else {
          // a question replaced the picker: close it, and say why unless the user cancelled
          closeDialog();
          if ((e.message || '') !== t('cancel')) fail(e);
          resolve(null);
        }
      } finally { busy = false; }
    };
    let seq = 0, timer = 0;
    const draw = async () => {
      const my = ++seq;
      const text = q.value.trim();
      if (!text) { list.replaceChildren(h('div', { class: 'empty-li', text: t('searchItems') })); return; }
      const hits = await api('GET', '/api/search?kind=item&limit=30&q=' + encodeURIComponent(text)).catch(() => []);
      if (my !== seq) return;
      list.replaceChildren(...hits.filter((x) => !exclude.includes(x.id)).map((x) => entryRow(x, { showPath: true, pick: choose })));
      if (!list.children.length) list.append(h('div', { class: 'empty-li', text: t('nothing') }));
    };
    q.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(draw, 200); });
    openDialog(title, h('div', {}, q, err, h('div', { class: 'field' }, list)));
    onDialogClosed(() => resolve(null));
    draw();
    focusUnlessTouch(q);
  });
}

// what a main item is busy with: { name, use: text or null, loan: holder text or null } – from a list entry
// (in_use, in_use_note, lent, lent_to) or a full entry (in_use, in_use_note, loans)
function busyOf(x) {
  const note = (x.in_use_note || '').replace('With me / on the go', t('withMeProject'));
  const holder = x.loans ? (x.loans[0] || {}).holder : x.lent ? x.lent_to : null;
  return { name: x.name + (x.label ? ' · ' + x.label : ''), use: x.in_use ? note : null, loan: holder ? holderText(holder) : null };
}
const projPart = (txt) => (txt ? ' (' + txt + ')' : '');

// a yes/no question in the dialog (yes is preselected); null when the dialog was closed
function askYesNo(title, question) {
  return new Promise((resolve) => {
    let done = false;
    const answer = (v) => { if (!done) { done = true; resolve(v); } };
    const yes = h('button', { class: 'primary small', text: t('yes'), onclick: () => answer(true) });
    openDialog(title, h('div', { class: 'form' }, h('p', { text: question }),
      h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'small', text: t('no'), onclick: () => answer(false) }), yes)));
    onDialogClosed(() => answer(null));
    setTimeout(() => yes.focus(), 30);
  });
}

// attaching to a busy main item: ask whether the accessory joins its use / loan. {} when not busy, null = cancelled.
async function joinQuestions(main, accName) {
  const b = busyOf(main);
  const out = {};
  if (b.use !== null) {
    const v = await askYesNo(accName, t('joinUseQ').replace('%m', b.name).replace('%p', b.use ? ' ' + t('forProject') + ' ' + b.use : '').replace('%a', accName));
    if (v === null) return null;
    out.join_use = v;
  }
  if (b.loan) {
    const v = await askYesNo(accName, t('joinLoanQ').replace('%m', b.name).replace('%h', b.loan).replace('%a', accName));
    if (v === null) return null;
    out.join_loan = v;
  }
  return out;
}

function joinedToast(r) {
  if (r && r.skipped && r.skipped.length) toast(t('notAlong') + ': ' + r.skipped.join('; '), true);
  else toast(t('saved'));
}

// attach (or put back) acc to main, asking first when main is in use or lent
async function attachTo(acc, main) {
  const j = await joinQuestions(main, acc.name);
  closeDialog();
  if (j === null) return;
  try { joinedToast(await api('POST', `/api/entries/${acc.id}/attach`, Object.assign({ to: main.id }, j))); route(); } catch (err) { fail(err); }
}

// take an accessory out: put it elsewhere (still belongs – a new place is required) or detach it
function takeOutDialog(acc) {
  const pickAndSend = async (keep) => {
    const to = await pickLocation(t('moveTo'), { kindOK: (l) => allowedIn('item', l.kind, l.direct) });
    if (!to) return;
    try { await api('POST', `/api/entries/${acc.id}/take-out`, { to: to.id, keep_link: keep }); toast(t('saved')); route(); } catch (err) { fail(err); }
  };
  openDialog(t('takeOut') + ' – ' + acc.name, h('div', { class: 'form' },
    h('p', { class: 'muted', text: t('takeOutQ2') }),
    h('div', { class: 'morelist field' },
      h('button', { class: 'block primary', text: t('putElsewhereKeep'), onclick: () => pickAndSend(true) }),
      h('button', { class: 'block', text: t('detachHere'), onclick: async () => { closeDialog(); await detachAcc(acc); } }),
      h('button', { class: 'block', text: t('detachElsewhere'), onclick: () => pickAndSend(false) }))));
}

async function detachAcc(acc) {
  try { await api('POST', `/api/entries/${acc.id}/take-out`, { keep_link: false }); toast(t('saved')); route(); } catch (err) { fail(err); }
}

function panel(title, ...body) {
  const head = title instanceof Node ? title : h('div', { class: 'panel-head' }, h('h3', { text: title }));
  return h('section', { class: 'panel' }, head, ...body);
}

function col(...kids) { return h('div', { class: 'col', 'data-bg': true }, ...kids); }

// ---------- dialog
function openDialog(title, body) {
  $('dlg-title').textContent = title;
  const b = $('dlg-body');
  b.replaceChildren(body);
  b.scrollTop = 0;
  const d = $('dlg');
  if (!d.open) d.showModal();
  document.documentElement.classList.add('dialog-open');
  syncViewport();
  return d;
}
// the visible part of the screen (smaller while the on-screen keyboard is open) – dialogs are sized by it (app.css)
function syncViewport() {
  const v = window.visualViewport;
  if (!v) return;
  const st = document.documentElement.style;
  st.setProperty('--vvh', Math.round(v.height) + 'px');
  st.setProperty('--vvt', Math.round(v.offsetTop) + 'px');
}
// touch screens: no automatic focus on a list's filter field – the keyboard would cover half of the list
const touchScreen = () => window.matchMedia && window.matchMedia('(pointer: coarse)').matches;
function focusUnlessTouch(el) { if (!touchScreen()) setTimeout(() => el.focus(), 50); }
function closeDialog() { const d = $('dlg'); if (d.open) d.close(); document.documentElement.classList.remove('dialog-open'); } // the close event comes later (async)
// onDialogClosed runs fn once when the dialog is really closed. Closing one dialog and opening the next in the same
// click queues the first one's close event; it arrives while the next dialog is already open and must not end it.
// keep: stay registered for every close (otherwise it runs once).
function onDialogClosed(fn, keep) {
  const d = $('dlg');
  const l = () => { if (d.open) return; if (!keep) d.removeEventListener('close', l); fn(); };
  d.addEventListener('close', l);
}

// ---------- label list (localStorage)
const queue = {
  get() { try { return JSON.parse(localStorage.getItem('wohin.labels') || '[]'); } catch (_) { return []; } },
  set(ids) { localStorage.setItem('wohin.labels', JSON.stringify(ids)); updateNav(); },
  add(id) { const q = queue.get(); if (!q.includes(id)) q.push(id); queue.set(q); },
  remove(id) { queue.set(queue.get().filter((x) => x !== id)); },
};
function updateNav() {
  const n = queue.get().length;
  $('nav-labels').textContent = t('labels') + (n ? ' (' + n + ')' : '');
}

// ---------- history: forms and other passing pages don't stay in the back stack
// prevHash = the page the last navigation came from; formOrigin = the page a form was opened from (kept while one form
// replaces another, as "save & add another" does). Leaving a form or a deleted page: back when the target is where we
// came from, otherwise the target replaces the current entry – so swipe-back after saving goes to the list / parent /
// search results, never into the form again.
let prevHash = '', formOrigin = '', pendingReplace = null, nextPrev = null;
const isForm = (x) => /^#\/(new|edit|edit-type)\//.test(x || '');
const isTransient = (x) => /^#\/code\//.test(x || ''); // the "unknown code" page resolves itself once the code exists
function onHashChange(ev) {
  if (pendingReplace) { const to = pendingReplace; pendingReplace = null; nextPrev = ''; location.replace(to); return; }
  const old = ev && ev.oldURL ? (new URL(ev.oldURL).hash || '#/') : '';
  // after a replace or a back of ours the page we came from is not the one that was shown before
  prevHash = nextPrev !== null ? nextPrev : old;
  nextPrev = null;
  if (isForm(location.hash) && !isForm(old)) formOrigin = old;
  route();
}
function leaveTo(target) {
  const inForm = isForm(location.hash);
  const origin = inForm ? formOrigin : prevHash;
  if (origin && origin === target) { nextPrev = ''; history.back(); return; }
  if (origin && isTransient(origin)) { pendingReplace = target; history.back(); return; }
  nextPrev = inForm ? formOrigin : prevHash; // the replaced entry's predecessor stays the page before it
  location.replace(target);
}
function cancelForm() {
  if (formOrigin) { nextPrev = ''; history.back(); } else location.replace('#/');
}

// ---------- router
let current = '';
async function route() {
  busyRelease();
  const hash = location.hash.replace(/^#/, '') || '/';
  current = hash;
  const [path, qs] = hash.split('?');
  const params = new URLSearchParams(qs || '');
  const parts = path.split('/').filter(Boolean).map(decodeURIComponent);
  closeDialog();
  document.title = document.body.dataset.title;
  if (parts[0] !== 's') $('q').value = '';
  searchSeq++; // drop results of a search still on its way
  const sv = $('searchview'); sv.hidden = true; sv.replaceChildren(); view().hidden = false;
  await refreshBag();
  try {
    switch (parts[0]) {
      case undefined: return await home();
      case 'bag': return await bagView();
      case 's': return await searchView(parts.slice(1).join('/'));
      case 'e': return await entryView(+parts[1]);
      case 'new': return await formView({ kind: parts[1], parent: params.get('parent'), code: params.get('code'), type: params.get('type'), goes: params.get('goes') });
      case 't': return await typeView(+parts[1]);
      case 'edit-type': return await typeEditView(+parts[1]);
      case 'types': return await typesView();
      case 'projects': return await projectsView(params.get('all') === '1');
      case 'p': return await projectView(+parts[1]);
      case 'edit': return await formView({ id: +parts[1] });
      case 'code': return await codeView(parts.slice(1).join('/'));
      case 'labels': return await labelsView();
      case 'connect': return await connectView(params);
      case 'settings': return await settingsView();
      default: location.replace('#/');
    }
  } catch (e) {
    view().replaceChildren(col(h('p', { class: 'empty', 'data-bg': true, text: e.message })));
  }
}

function render(...kids) {
  view().replaceChildren(col(...kids));
  view().scrollTop = 0;
  window.scrollTo(0, 0); // phones scroll the page itself
  if (highlightId) requestAnimationFrame(showHighlight);
}

// ---------- home
async function home() {
  const [sites, hist, stats, loans, projects] = await Promise.all([api('GET', '/api/entries'), api('GET', '/api/history?limit=15'), api('GET', '/api/stats'), api('GET', '/api/loans'), api('GET', '/api/projects')]);
  const head = h('div', { class: 'panel-head' }, h('h3', { text: t('sites') }), h('span', { class: 'spacer' }),
    h('a', { class: 'btn small ghost', href: '#/projects', text: t('projects') }),
    h('a', { class: 'btn small ghost', href: '#/types', text: t('types') }),
    bagOn() ? h('a', { class: 'btn small ghost', href: '#/bag', text: t('bag') }) : h('button', { class: 'small ghost', text: t('packBag'), onclick: bagStartDialog }));
  const list = h('div', { class: 'list' }, sites.map((x) => entryRow(x)));
  if (!sites.length) list.append(h('div', { class: 'empty-li', text: t('noSites') }));
  const foot = h('div', { class: 'panel-foot' },
    h('span', { class: 'meta spacer', text: `${stats.item} ${t('itemsP')} · ${stats.box} ${t('boxesP')} · ${stats.place} ${t('placesP')}` }),
    h('a', { class: 'btn primary', href: '#/new/site', text: t('newSite') }));
  const kids = [panel(head, list, foot)];
  const withMe = projects.find((p) => p.builtin);
  if (withMe && withMe.open) {
    const wp = await api('GET', '/api/projects/' + withMe.id);
    kids.push(panel(h('div', { class: 'panel-head' }, h('h3', {}, h('a', { class: 'plain', href: '#/p/' + withMe.id, text: projectName(withMe) })), h('span', { class: 'meta', text: String(wp.uses.length) })),
      h('div', { class: 'list' }, wp.uses.map((u) => entryRow(u.entry, { showPath: true })))));
  }
  if (loans.length) {
    kids.push(panel(h('div', { class: 'panel-head' }, h('h3', { text: t('lentOut') }), h('span', { class: 'meta', text: String(loans.length) })),
      h('div', { class: 'list' }, loans.map((l) => entryRow(l.entry, { showPath: true })))));
  }
  if (hist.length) kids.push(panel(t('recent'), h('div', { class: 'panel-body hist' }, hist.map(eventRow))));
  render(...kids);
}

// history details come from the server in English; translate the known pieces
const FIELDS_DE = { name: 'Name', description: 'Beschreibung', category: 'Kategorie', tags: 'Tags', properties: 'Eigenschaften', quantity: 'Menge',
  unit: 'Einheit', notes: 'Notizen', kind: 'Art', code: 'Code', direct: 'selbst ein Ort', ports: 'Anschlüsse', label: 'Bezeichnung', type: 'Typ', 'type details': 'Typangaben' };
function detailText(ev) {
  const d = ev.detail || '';
  if (!DE) return d;
  switch (ev.action) {
    case 'created': return d.replace(/\((\d+) from (.+)\)$/, '($1 aus $2)');
    case 'deleted': return d.replace(/^from /, 'aus ');
    case 'photo': return d === 'photo added' ? 'Foto hinzugefügt' : d === 'photo removed' ? 'Foto entfernt' : d;
    case 'code': return d.replace(/^alias (.*) added$/, 'Code $1 verknüpft').replace(/^alias (.*) removed$/, 'Code $1 entfernt');
    case 'in_use': return d.replace(/no longer in use/, 'nicht mehr in Benutzung').replace(/in use for /, 'in Benutzung für ').replace(/(^|\d+ )in use/, '$1in Benutzung');
    case 'quantity': return d.replace(/not counted/g, 'nicht gezählt').replace(/\bmany\b/g, 'viele').replace(/\((\d+) left\)$/, '(noch $1)').replace(/^\+(\d+) from /, '+$1 aus ');
    case 'attached': return d.replace(/^put back with /, 'zurückgelegt zu ').replace(/^to /, '');
    case 'taken out': return d.replace(/^of (.*) \(still belongs to it\)/, 'aus $1 (gehört weiterhin dazu)');
    case 'detached': return d.replace(/^no longer belongs to /, 'gehört nicht mehr zu ').replace(/\(it was deleted\)/, '(gelöscht)').replace(/\(it is no longer an item\)/, '(kein Gegenstand mehr)');
    case 'accessory': return d.replace(/ put back$/, ' zurückgelegt').replace(/ taken out/, ' herausgenommen').replace(/ now belongs to /, ' gehört jetzt zu ').replace(/\(deleted\)/, '(gelöscht)').replace(/\(no longer an item\)/, '(kein Gegenstand mehr)');
    case 'lent': return d.replace(/^(\d+ )?to (.+?)( until (\S+))?$/, (_, n, who, __, due) => (n || '') + holderText(who) + (due ? ' bis ' + fmtDue(due) : ''));
    case 'returned': return d.replace(/^(\d+ )?from (.+)$/, (_, n, who) => (n || '') + 'von ' + who);
    case 'edited': {
      const m = d.match(/^(.*?)( \(was "(.*)"\))?$/);
      const fields = m[1].split(', ').map((f) => FIELDS_DE[f] || f).join(', ');
      return fields + (m[2] ? ` (vorher „${m[3]}“)` : '');
    }
  }
  return d;
}

function eventRow(ev) {
  const what = h('span', { class: 'what' });
  if (ev.action !== 'deleted') what.append(h('a', { href: '#/e/' + ev.entry_id, text: ev.entry_name }));
  else what.append(h('span', { text: ev.entry_name }));
  // photo/code lines say it all in their detail ("photo added"); the others name the action first
  if ((ev.action === 'photo' || ev.action === 'code' || ev.action === 'in_use') && ev.detail) what.append(' – ' + detailText(ev));
  else what.append(' ' + t(ev.action + 'Ev') + (ev.detail ? ' – ' + detailText(ev) : ''));
  return h('div', { class: 'ev' }, h('span', { class: 'meta', text: ago(ev.at) }), what);
}

// ---------- search
// The search box shows its results over the current page instead of replacing it: clearing the box brings the page
// back exactly as it was (a half-filled form keeps its input). Only opening a result navigates.
let searchTimer = 0, searchSeq = 0, searchScroll = 0;
function searchOverlay(on) {
  const sv = $('searchview');
  if (on === !sv.hidden) return;
  if (on) searchScroll = window.scrollY;
  view().hidden = on;
  sv.hidden = !on;
  if (!on) { sv.replaceChildren(); window.scrollTo(0, searchScroll); }
}
function setupSearch() {
  const q = $('q');
  q.placeholder = t('search');
  q.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(async () => {
      const v = q.value.trim();
      if (!v) { searchOverlay(false); return; }
      const seq = ++searchSeq;
      let kids;
      try { kids = await searchKids(v); } catch (e) { kids = [h('p', { class: 'empty', 'data-bg': true, text: e.message })]; }
      if (seq !== searchSeq || !q.value.trim()) return; // a newer query or a cleared box won
      searchOverlay(true);
      $('searchview').replaceChildren(col(...kids));
      window.scrollTo(0, 0);
    }, 220);
  });
  $('search-form').addEventListener('submit', (ev) => { ev.preventDefault(); q.blur(); });
}

async function searchKids(q) {
  const [hits, types] = await Promise.all([api('GET', '/api/search?q=' + encodeURIComponent(q)), api('GET', '/api/types?limit=6&q=' + encodeURIComponent(q))]);
  const head = h('div', { class: 'panel-head' }, h('h3', { text: '„' + q + '“' }), h('span', { class: 'spacer' }), h('span', { class: 'meta', text: hits.length + ' ' + t('results') }));
  const list = h('div', { class: 'list' }, hits.map((x) => withBagBtn(x, entryRow(x, { showPath: true }))));
  if (!hits.length) list.append(h('div', { class: 'empty-li', text: t('nothing') }));
  const kids = [];
  if (types.length) kids.push(panel(h('div', { class: 'panel-head' }, h('h3', { text: t('types') }), h('span', { class: 'spacer' }), h('a', { class: 'btn small ghost', href: '#/types', text: t('allTypes') })),
    h('div', { class: 'list' }, types.map(typeRow))));
  kids.push(panel(head, list));
  return kids;
}

// #/s/<query> as a page of its own (links, reload)
async function searchView(q) {
  if ($('q').value !== q) $('q').value = q;
  render(...await searchKids(q));
}

// ---------- entry
async function entryView(id) {
  const e = await api('GET', '/api/entries/' + id);
  if (e.is_bag) { location.replace('#/bag'); return; }
  document.title = e.name + ' – ' + document.body.dataset.title;
  const title = h('div', { class: 'title' }, h('h2', { text: e.name }), e.code ? h('span', { class: 'codetag', text: e.code }) : null,
    h('span', { class: 'badge', text: t(e.kind) }));
  if (e.label) title.append(h('span', { class: 'label-sub', text: e.label }));
  const head = h('div', { class: 'ehead' });
  head.append(crumbs(e.path));
  head.append(title);
  for (const u of e.uses || []) {
    const qty = u.quantity !== null && u.quantity !== undefined ? `${u.quantity}${e.unit ? ' ' + e.unit : '×'} ` : '';
    const proj = u.project_id ? h('a', { href: '#/p/' + u.project_id, text: projectName(u) }) : null;
    head.append(h('div', { class: 'note warn statusline' },
      h('span', {}, qty + t('inUse') + (proj ? ' · ' + t('forProject') + ' ' : ''), proj, (u.note ? ' – ' + u.note : '') + ' · ' + t('sinceW') + ' ' + fmtDate(u.since)),
      h('button', { class: 'small ghost', text: t('endUse'), onclick: async () => { try { await api('POST', `/api/uses/${u.id}/end`); route(); } catch (err) { fail(err); } } })));
  }
  if (e.in_bag) {
    head.append(h('div', { class: 'note warn statusline' },
      h('span', { text: t('inBagNow') + (e.bag_from && e.bag_from.length ? ' · ' + t('cameFrom') + ' ' + pathText(e.bag_from) : '') }),
      h('span', { class: 'row' },
        e.bag_from && e.bag_from.length ? h('button', { class: 'small ghost', text: t('putBackOne'), onclick: () => bagReturn([e.id]) }) : null,
        h('a', { class: 'btn small ghost', href: '#/bag', text: t('bag') }))));
  }
  if (e.belongs_to) {
    const m = e.belongs_to;
    head.append(h('div', { class: 'note statusline' },
      h('span', {}, t('belongsTo') + ' ', h('a', { href: '#/e/' + m.id, text: m.name + (m.label ? ' · ' + m.label : '') }),
        ...(e.belongs_chain || []).slice(1).flatMap((c) => [' → ', h('a', { href: '#/e/' + c.id, text: c.name })]),
        ' · ' + (e.attached ? t('attachedNow') : t('takenOut'))),
      h('span', { class: 'row' },
        e.attached ? h('button', { class: 'small ghost', text: t('takeOut'), onclick: () => takeOutDialog(e) })
          : h('button', { class: 'small ghost', text: t('putBack'), onclick: () => attachTo(e, m) }),
        h('button', { class: 'small ghost', text: t('detach'), onclick: () => detachAcc(e) }))));
    if (e.attached) {
      const b = busyOf(m);
      if (b.use !== null && !(e.uses || []).length) head.append(h('div', { class: 'note', text: t('mainUsedNotAcc').replace('%p', projPart(b.use)) }));
      if (b.loan && !(e.loans || []).length) head.append(h('div', { class: 'note', text: t('mainLentNotAcc').replace('%h', b.loan) }));
    }
  }
  for (const l of e.loans || []) {
    const qty = l.quantity !== null && l.quantity !== undefined ? ` · ${l.quantity}${e.unit ? ' ' + e.unit : ''}` : '';
    const due = l.due ? ` · ${t('until')} ${fmtDue(l.due)}${l.overdue ? ' (' + t('overdue') + ')' : ''}` : '';
    head.append(h('div', { class: 'note statusline' + (l.overdue ? ' err' : ' warn') },
      h('span', { text: `${holderText(l.holder)}${qty} · ${t('sinceW')} ${fmtDate(l.since)}${due}${l.note ? ' – ' + l.note : ''}` }),
      h('button', { class: 'small ghost', text: t('giveBack'), onclick: async () => { try { await api('POST', `/api/loans/${l.id}/return`); toast(t('saved')); route(); } catch (err) { fail(err); } } })));
  }
  if (e.bulk) head.append(h('div', { class: 'note statusline' }, h('span', {}, h('span', { class: 'tag', text: t('many') }), ' ' + t('manyHint'))));
  if (e.quantity !== null && e.quantity !== undefined) {
    const n = h('span', { class: 'n', text: e.quantity });
    const step = async (d) => {
      try { const x = await api('POST', `/api/entries/${id}/quantity`, { delta: d }); n.textContent = x.quantity; } catch (err) { fail(err); }
    };
    head.append(h('div', { class: 'qty' }, h('button', { class: 'icon-btn', 'aria-label': '-1', onclick: () => step(-1), text: '−' }), n,
      h('button', { class: 'icon-btn', 'aria-label': '+1', onclick: () => step(1), text: '+' }), e.unit ? h('span', { class: 'muted', text: e.unit }) : null));
  }
  const info = [];
  if (e.category) info.push(h('span', { class: 'tag', text: e.category }));
  for (const tg of e.tags) info.push(h('span', { class: 'tag', text: '#' + tg }));
  if (info.length) head.append(h('div', { class: 'row' }, info));
  if (e.description) head.append(h('p', { class: 'desc', text: e.description }));
  if (e.props.length) head.append(h('table', { class: 'kv' }, e.props.map((p) => h('tr', {}, h('td', { text: p.k }), h('td', { text: p.v })))));
  if (e.ports && e.ports.length) {
    head.append(h('div', { class: 'row' }, h('span', { class: 'meta', text: t('ports') + ':' }),
      e.ports.map((p) => h('a', { class: 'tag porttag', href: `#/connect?fs=${encodeURIComponent(p.standard)}&fd=${p.side}`, text: portLabel(p) }))));
  }
  if (e.notes) head.append(h('p', { class: 'notes', text: e.notes }));
  if (e.aliases.length) head.append(h('div', { class: 'row' }, h('span', { class: 'meta', text: t('aliases') + ':' }),
    e.aliases.map((a) => h('span', { class: 'codetag', text: a.code }))));

  const photoInput = h('input', { type: 'file', accept: 'image/*', multiple: true, onchange: () => uploadPhotos(id, photoInput.files, photos) });
  // the main actions stay visible, the rest goes under "More…" (a phone has room for one or two rows)
  const more = [];
  if (e.type_id) more.push([t('typeT'), () => { closeDialog(); location.hash = '#/t/' + e.type_id; }]);
  if (e.kind !== 'site') more.push([t('label'), () => labelDialog(e)]);
  more.push([t('addAlias'), () => aliasDialog(e)]);
  if (e.kind === 'item' && !e.belongs_to) more.push([t('belongsToBtn'), async () => {
    closeDialog();
    let r = null;
    const m = await pickItem(t('pickMain'), [e.id, ...(e.accessories || []).map((a) => a.id)], async (x) => {
      const j = await joinQuestions(x, e.name);
      if (j === null) throw new Error(t('cancel'));
      r = await api('POST', `/api/entries/${e.id}/attach`, Object.assign({ to: x.id }, j));
    });
    if (m) { joinedToast(r); route(); }
  }]);
  if (e.ports && e.ports.length) more.push([t('whatFits'), () => fitsDialog(e)]);
  if (!e.children.length) more.push([t('del'), () => { closeDialog(); delEntry(e); }, 'danger']);
  const moreDialog = () => openDialog(e.name, h('div', { class: 'morelist' }, more.map(([label, fn, cls]) => h('button', { class: 'block' + (cls ? ' ' + cls : ''), text: label, onclick: fn }))));
  const actions = h('div', { class: 'actions' },
    bagOn() && canBag(e) ? h('button', { class: 'small primary', text: t('toBag'), onclick: () => addToBag(e) }) : null,
    h('a', { class: 'btn small', href: '#/edit/' + id, text: t('edit') }),
    e.kind !== 'site' ? h('button', { class: 'small', onclick: () => moveDialog(e), text: t('move') }) : null,
    h('label', { class: 'btn small filepick' }, t('photo'), photoInput),
    e.kind === 'item' && freeUnits(e) > 0 ? h('button', { class: 'small', onclick: () => inUseDialog(e), text: t('inUseBtn') }) : null,
    e.kind === 'item' && freeUnits(e) > 0 ? h('button', { class: 'small', text: t('takeAlong'), onclick: async () => {
      try { alongToast(await api('POST', `/api/entries/${id}/uses`, { project: 'me', quantity: e.quantity !== null && e.quantity !== undefined ? freeUnits(e) : null })); route(); } catch (err) { fail(err); }
    } }) : null,
    (e.kind === 'item' || e.kind === 'box') && !e.bulk && !(e.quantity === null && (e.loans || []).length) ? h('button', { class: 'small', onclick: () => lendDialog(e), text: t('lend') }) : null,
    e.kind === 'item' && e.quantity !== null && e.quantity !== undefined && freeUnits(e) > 0 ? h('button', { class: 'small', onclick: () => moveSomeDialog(e), text: t('moveSome') }) : null,
    h('button', { class: 'small', onclick: moreDialog, text: t('more') }));
  head.append(actions);

  const photos = h('div', { class: 'photos' });
  e.photos.forEach((p) => photos.append(photoTile(e, p)));
  const photoPanel = panel(t('photos'), h('div', { class: 'panel-body' }, photos));
  photoPanel.hidden = !e.photos.length;
  photos.dataset.panel = '1';
  photos._panel = photoPanel;

  const addBtns = h('div', { class: 'row' });
  for (const k of ['item', 'box', 'place']) {
    if (allowedIn(k, e.kind, e.direct)) addBtns.append(h('a', { class: 'btn small', href: `#/new/${k}?parent=${id}`, text: '+ ' + t(k) }));
  }
  const contHead = h('div', { class: 'panel-head' }, h('h3', { text: t('contents') }), h('span', { class: 'meta', text: String(e.children.length) }), h('span', { class: 'spacer' }), addBtns);
  const list = h('div', { class: 'list' }, childRows(e.children));
  if (!e.children.length) list.append(h('div', { class: 'empty-li', text: t('empty') }));

  const kids = [h('section', { class: 'panel' }, head), photoPanel];
  if (e.kind !== 'item') kids.push(panel(contHead, list)); // nothing goes into an item
  if (e.kind === 'item') {
    const accs = e.accessories || [];
    const byId = Object.fromEntries(accs.map((a) => [a.id, a]));
    const mainOf = (a) => (a.goes_with === e.id ? e : byId[a.goes_with] || { id: a.goes_with, name: a.goes_with_name });
    const accHead = h('div', { class: 'panel-head' }, h('h3', { text: t('accessories') }), accs.length ? h('span', { class: 'meta', text: String(accs.length) }) : null,
      h('span', { class: 'spacer' }), h('a', { class: 'btn small', href: '#/new/item?goes=' + e.id, text: t('newAccessory') }),
      h('button', { class: 'small', text: t('addAccessory'), onclick: async () => {
        let r = null;
        const a = await pickItem(t('pickAccessory'), [e.id, ...(e.belongs_chain || []).map((c) => c.id), ...accs.filter((x) => x.attached && x.goes_with === e.id).map((x) => x.id)], async (x) => {
          const j = await joinQuestions(e, x.name);
          if (j === null) throw new Error(t('cancel'));
          r = await api('POST', `/api/entries/${x.id}/attach`, Object.assign({ to: e.id }, j));
        });
        if (a) { joinedToast(r); route(); }
      } }));
    const accList = h('div', { class: 'list' }, accs.map((a) => {
      const row = entryRow(Object.assign({}, a, { path: a.attached ? [] : a.path }), { showPath: !a.attached, accessory: true });
      row.style.paddingLeft = (18 + 22 * ((a.depth || 1) - 1)) + 'px';
      const sub = row.querySelector('.sub');
      const mm = mainOf(a);
      const mb = busyOf(mm);
      let state = (a.depth > 1 ? '→ ' + a.goes_with_name + ' · ' : '') + (a.attached ? t('attachedNow') : t('elsewhere') + ': ' + pathText(a.path));
      if (a.attached && mb.use !== null && !a.in_use) state += ' · ' + t('notInUseToo');
      if (a.attached && mb.loan && !a.lent) state += ' · ' + t('notLentToo');
      if (sub) sub.textContent = state + (a.category ? ' · ' + a.category : '');
      else row.querySelector('.main').append(h('span', { class: 'sub', text: state }));
      return h('div', { class: 'accrow' }, row, h('span', { class: 'accbtns' },
        a.attached ? h('button', { class: 'small ghost', text: t('takeOut'), onclick: () => takeOutDialog(a) })
          : h('button', { class: 'small ghost', text: t('putBack'), onclick: () => attachTo(a, mm) }),
        h('button', { class: 'small ghost', text: t('detach'), onclick: () => detachAcc(a) })));
    }));
    if (!accs.length) accList.append(h('div', { class: 'empty-li', text: t('accHint') }));
    kids.push(panel(accHead, accList));
  }
  if (e.history.length) kids.push(panel(t('history'), h('div', { class: 'panel-body hist' }, e.history.map(eventRow))));
  render(...kids);
}

// a photo: tap = large view (make cover, delete); the × in the corner deletes it right away (after asking)
function photoTile(e, p) {
  const del = async () => {
    if (!confirm(t('photoDelQ'))) return;
    try { await api('DELETE', `/api/entries/${e.id}/photos/${p.id}`); closeDialog(); toast(t('photoDeleted')); route(); } catch (err) { fail(err); }
  };
  const img = h('img', { src: '/photos/' + p.thumb, alt: '', loading: 'lazy' });
  img.addEventListener('click', () => {
    const body = h('div', {}, h('img', { class: 'bigphoto', src: '/photos/' + p.file, alt: '' }),
      h('div', { class: 'row' },
        h('button', { class: 'small', text: t('cover'), onclick: async () => { try { await api('POST', `/api/entries/${e.id}/photos/${p.id}/cover`); closeDialog(); route(); } catch (err) { fail(err); } } }),
        h('span', { class: 'spacer' }),
        h('button', { class: 'small danger', text: t('photoDel'), onclick: del })));
    openDialog(e.name, body);
  });
  return h('div', { class: 'phototile' }, img, h('button', { class: 'photodel', type: 'button', text: '×', title: t('photoDel'), 'aria-label': t('photoDel'), onclick: del }));
}

// uploads show a dimmed preview with a growing bar right away
function uploadPhotos(id, files, grid) {
  const jobs = [];
  for (const f of files) {
    if (f.size > 30 * 1024 * 1024) { toast(t('fileTooBig'), true); continue; }
    const url = URL.createObjectURL(f);
    const bar = h('i');
    const tile = h('div', { class: 'uploading' }, h('img', { src: url, alt: '' }), h('span', { class: 'up-label', text: t('uploading') }), h('div', { class: 'up-bar' }, bar));
    if (grid) { grid.append(tile); if (grid._panel) grid._panel.hidden = false; }
    const end = busyStart();
    jobs.push(new Promise((resolve0) => {
      const resolve = () => { end(true); resolve0(); };
      const fd = new FormData();
      fd.append('photo', f);
      const xhr = new XMLHttpRequest();
      xhr.open('POST', `/api/entries/${id}/photos`);
      xhr.setRequestHeader('X-Wohin', '1');
      xhr.upload.onprogress = (ev) => { if (ev.lengthComputable) bar.style.width = Math.round(ev.loaded / ev.total * 100) + '%'; };
      xhr.onload = () => {
        URL.revokeObjectURL(url);
        if (xhr.status >= 300) { let m = xhr.statusText; try { m = JSON.parse(xhr.responseText).error; } catch (_) {} toast(m, true); tile.remove(); }
        resolve();
      };
      xhr.onerror = () => { toast('upload failed', true); tile.remove(); resolve(); };
      xhr.send(fd);
    }));
  }
  return Promise.all(jobs).then(() => { if (grid && location.hash === '#/e/' + id) route(); });
}

async function delEntry(e) {
  if (!confirm(t('confirmDel') + '\n' + e.name)) return;
  try {
    await api('DELETE', '/api/entries/' + e.id);
    toast(t('deleted'));
    leaveTo(e.parent_id ? '#/e/' + e.parent_id : '#/');
  } catch (err) { fail(err); }
}

// ---------- location picker (move, choose parent, assign code)
async function pickLocation(title, opts) {
  opts = opts || {};
  const locs = await api('GET', '/api/locations');
  return new Promise((resolve) => {
    const filter = h('input', { type: 'search', placeholder: t('filter'), autocomplete: 'off' });
    const list = h('div', { class: 'list' });
    const draw = () => {
      const q = filter.value.trim().toLowerCase();
      list.replaceChildren();
      let n = 0;
      if (opts.allowTop && !q) list.append(h('div', { class: 'li pick', role: 'button', onclick: () => { closeDialog(); resolve({ id: 0 }); } }, h('span', { class: 'main' }, h('span', { class: 'name', text: t('top') }))));
      for (const l of locs) {
        if (opts.exclude && (l.id === opts.exclude || (l.path || []).some((p) => p.id === opts.exclude))) continue;
        if (opts.kindOK && !opts.kindOK(l)) continue;
        const text = (pathText(l.path) + ' ' + l.name + ' ' + (l.code || '') + ' ' + (l.description || '')).toLowerCase();
        if (q && !q.split(/\s+/).every((w) => text.includes(w))) continue;
        list.append(entryRow(l, { showPath: true, pick: (x) => { closeDialog(); resolve(x); } }));
        if (++n >= 200) break;
      }
      if (!list.children.length) list.append(h('div', { class: 'empty-li', text: t('nothing') }));
    };
    filter.addEventListener('input', draw);
    const codeIn = h('input', { placeholder: t('byCode'), autocomplete: 'off', enterkeyhint: 'go' });
    const goCode = async () => {
      const c = codeIn.value.trim();
      if (!c) return;
      try { const r = await api('GET', '/api/code/' + encodeURIComponent(c)); closeDialog(); resolve({ id: r.id }); } catch (err) { fail(err); }
    };
    codeIn.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); goCode(); } });
    const codeRow = h('div', { class: 'row field' }, codeIn, h('button', { class: 'small', text: t('go'), onclick: goCode }), scanButton((c) => { codeIn.value = c; goCode(); }));
    codeIn.classList.add('spacer');
    const body = h('div', {}, filter, h('div', { class: 'field' }, list), codeRow);
    const d = openDialog(title, body);
    onDialogClosed(() => resolve(null));
    draw();
    focusUnlessTouch(filter);
  });
}

async function moveDialog(e) {
  const to = await pickLocation(t('moveTo') + (e.goes_with && e.attached ? ' (' + t('moveTakesOut') + ')' : ''), { exclude: e.id, kindOK: (l) => allowedIn(e.kind, l.kind, l.direct) });
  if (!to) return;
  try { await api('POST', `/api/entries/${e.id}/move`, { to: to.id }); toast(t('moved')); route(); } catch (err) { fail(err); }
}

// ---------- barcode scanning (BarcodeDetector where the browser has it)
function scanButton(onCode) {
  return h('button', { class: 'small', type: 'button', text: t('scan'), onclick: () => scan(onCode) });
}
async function scan(onCode) {
  if (!('BarcodeDetector' in window) || !navigator.mediaDevices) { toast(t('scanNo'), true); return; }
  let stream;
  try { stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' } }); } catch (err) { fail(err); return; }
  const video = h('video', { playsinline: true, muted: true, autoplay: true });
  video.srcObject = stream;
  const stop = () => stream.getTracks().forEach((tr) => tr.stop());
  const prevTitle = $('dlg-title').textContent, prevBody = Array.from($('dlg-body').childNodes);
  const wasOpen = $('dlg').open;
  openDialog(t('scan'), h('div', { class: 'scanner' }, video));
  const det = new window.BarcodeDetector();
  let alive = true;
  const restore = () => { if (wasOpen) { $('dlg-title').textContent = prevTitle; $('dlg-body').replaceChildren(...prevBody); } else closeDialog(); };
  const cancel = h('button', { class: 'small field', text: t('cancel'), onclick: () => { alive = false; stop(); restore(); } });
  $('dlg-body').append(cancel);
  const tick = async () => {
    if (!alive) return;
    try {
      const codes = await det.detect(video);
      if (codes.length) { alive = false; stop(); restore(); onCode(codes[0].rawValue.replace(/^.*\/c\//, '')); return; }
    } catch (_) { /* frame not ready */ }
    setTimeout(tick, 250);
  };
  setTimeout(tick, 400);
}

// ---------- extra codes
function aliasDialog(e) {
  const input = h('input', { placeholder: t('aliasPh'), autocomplete: 'off' });
  input.classList.add('spacer');
  const list = h('div', { class: 'list field' }, e.aliases.map((a) => h('div', { class: 'li' }, h('span', { class: 'main' }, h('span', { class: 'codetag name', text: a.code })),
    h('button', { class: 'small ghost danger', text: t('remove'), onclick: async () => {
      try { await api('DELETE', `/api/entries/${e.id}/aliases/${encodeURIComponent(a.code)}`); closeDialog(); route(); } catch (err) { fail(err); }
    } }))));
  const add = async (c) => {
    c = (c || input.value).trim();
    if (!c) return;
    try {
      if (!e.code) await api('PATCH', '/api/entries/' + e.id, { code: c });
      else await api('POST', `/api/entries/${e.id}/aliases`, { code: c });
      closeDialog(); toast(t('saved')); route();
    } catch (err) { fail(err); }
  };
  input.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); add(); } });
  openDialog(e.code ? t('aliases') : t('code'), h('div', {}, h('div', { class: 'row' }, input, h('button', { class: 'small primary', text: t('save'), onclick: () => add() }), scanButton(add)), e.aliases.length ? list : null));
  setTimeout(() => input.focus(), 50);
}

// ---------- labels
function labelDialog(e) {
  if (!e.code) {
    openDialog(t('label'), h('div', {}, h('p', { class: 'muted', text: t('noCode') }), h('div', { class: 'row' },
      h('button', { class: 'primary small', text: t('giveCode') + ' (' + t('autoCode') + ')', onclick: async () => {
        try { const x = await api('PATCH', '/api/entries/' + e.id, { auto_code: true }); e.code = x.code; labelDialog(e); route(); } catch (err) { fail(err); }
      } }),
      h('button', { class: 'small', text: t('code') + ' …', onclick: () => aliasDialog(e) }))));
    return;
  }
  const inQ = queue.get().includes(e.id);
  const qBtn = h('button', { class: 'small', text: inQ ? t('inQueue') : t('toQueue'), disabled: inQ, onclick: () => { queue.add(e.id); qBtn.textContent = t('inQueue'); qBtn.disabled = true; } });
  openDialog(t('label') + ' ' + e.code, h('div', { class: 'labels' },
    h('img', { class: 'labelimg', src: `/labels/${e.id}.png?v=${Date.now()}`, alt: e.code }),
    h('div', { class: 'row' }, h('a', { class: 'btn small primary', href: `/labels/${e.id}.png?download=1`, download: true, text: t('png') }),
      h('a', { class: 'btn small', href: `/labels/${e.id}.lbx`, download: true, text: t('lbx') }), qBtn),
    h('p', { class: 'meta', text: t('labelHint') })));
}

async function labelsView() {
  const ids = queue.get();
  const rows = h('div', { class: 'labels panel-body' });
  const valid = [];
  for (const id of ids) {
    let e;
    try { e = await api('GET', '/api/entries/' + id); } catch (_) { queue.remove(id); continue; }
    if (!e.code) continue;
    valid.push(id);
    rows.append(h('div', { class: 'lrow' }, h('img', { class: 'labelimg', src: `/labels/${id}.png`, alt: e.code }),
      h('a', { href: '#/e/' + id, text: e.name }), h('span', { class: 'spacer' }),
      h('a', { class: 'btn small ghost', href: `/labels/${id}.png?download=1`, download: true, text: 'PNG' }),
      h('button', { class: 'small ghost', text: t('remove'), onclick: () => { queue.remove(id); route(); } })));
  }
  if (!valid.length) rows.append(h('p', { class: 'muted', text: t('queueEmpty') }));
  const foot = h('div', { class: 'panel-foot' },
    h('span', { class: 'meta spacer', text: t('labelHint') }),
    valid.length ? h('button', { class: 'small ghost', text: t('clear'), onclick: () => { queue.set([]); route(); } }) : null,
    valid.length ? h('a', { class: 'btn primary', href: '/labels.lbx?ids=' + valid.join(','), download: true, text: t('allLbx') }) : null);
  render(panel(t('labels'), rows, foot));
}

// ---------- unknown code (from a scanned QR / typed /c/<code>)
async function codeView(code) {
  try { const r = await api('GET', '/api/code/' + encodeURIComponent(code)); location.replace('#/e/' + r.id); return; } catch (_) { /* unknown */ }
  const body = h('div', { class: 'panel-body' }, h('p', {}, h('span', { class: 'codetag', text: code }), ' ' + t('unknownText')),
    h('div', { class: 'row field' },
      h('a', { class: 'btn primary', href: '#/new/box?code=' + encodeURIComponent(code), text: t('newBoxCode') }),
      h('button', { text: t('assignCode'), onclick: async () => {
        const to = await pickLocation(t('assignCode'), {});
        if (!to) return;
        try {
          const e = await api('GET', '/api/entries/' + to.id);
          if (!e.code) await api('PATCH', '/api/entries/' + to.id, { code });
          else await api('POST', `/api/entries/${to.id}/aliases`, { code });
          location.replace('#/e/' + to.id); // the unknown-code page has done its job
        } catch (err) { fail(err); }
      } })));
  render(panel(t('unknownCode'), body));
}

// ---------- create / edit form
let vocab = null;
async function getVocab() { if (!vocab) vocab = await api('GET', '/api/vocab'); return vocab; }
let standardsCache = null;
async function getStandards() { if (!standardsCache) standardsCache = await api('GET', '/api/standards'); return standardsCache; }
const sideText = (side) => t(side);
function portLabel(p) { return p.standard + ' · ' + sideText(p.side) + (p.count > 1 ? ' ×' + p.count : '') + (p.label ? ' (' + p.label + ')' : ''); }
// the comparison form of a standard's name, like the server's ("USB-C", "usb c" and "USBC" are the same)
const normStd = (v) => String(v || '').toLowerCase().replace(/×/g, 'x').replace(/[^\p{L}\p{N}]/gu, '');

// stdField wraps a standard input with suggestions from the standards: the ones already used in the inventory first
// (most used first), then known ones not used yet; matches name, aliases and family as you type. Free text stays
// allowed. onPick(standard) runs when a suggestion is taken.
function stdField(input, stds, onPick) {
  input.removeAttribute('list');
  const box = h('div', { class: 'typeopts list stdopts', role: 'listbox' });
  box.hidden = true;
  let items = [], active = -1;
  const pick = (x) => { input.value = x.name; box.hidden = true; if (onPick) onPick(x); input.dispatchEvent(new Event('change')); };
  const mark = () => Array.from(box.children).forEach((c, i) => c.classList.toggle('sel', i === active));
  const draw = () => {
    const q = normStd(input.value);
    const found = [];
    for (const x of stds) {
      let rank = -1, via = '';
      for (const n of [x.name, ...(x.aliases || [])]) {
        const nn = normStd(n);
        const r = !q ? 1 : nn === q ? 3 : nn.startsWith(q) ? 2 : nn.includes(q) ? 1 : -1;
        if (r > rank) { rank = r; via = n === x.name ? '' : n; }
      }
      if (rank < 0 && q && normStd(x.family).includes(q)) rank = 0;
      if (rank < 0 || (!q && !x.uses)) continue; // an empty field shows only what is in use
      found.push({ x, rank, via });
    }
    found.sort((a, b) => (b.x.uses > 0) - (a.x.uses > 0) || b.rank - a.rank || b.x.uses - a.x.uses || a.x.name.localeCompare(b.x.name));
    items = found.slice(0, 8);
    active = -1;
    // nothing to suggest when the field already holds exactly the one match
    if (!items.length || (items.length === 1 && items[0].x.name === input.value.trim())) { box.hidden = true; return; }
    box.replaceChildren(...items.map(({ x, via }) => h('div', { class: 'li pick', role: 'option', onmousedown: (ev) => { ev.preventDefault(); pick(x); } },
      h('span', { class: 'main' }, h('span', { class: 'name', text: x.name }),
        h('span', { class: 'sub', text: [via ? t('alsoCalled') + ' ' + via : '', x.family, x.uses ? t('usedTimes').replace('%n', x.uses) : t('notUsedYet')].filter(Boolean).join(' · ') }),
        x.description ? h('span', { class: 'desc', text: x.description }) : null))));
    box.hidden = false;
  };
  // the description of the standard in the field (which end is which side …) right under it
  const info = h('div', { class: 'stdinfo' });
  const showInfo = () => {
    const q = normStd(input.value);
    const x = q ? stds.find((y) => normStd(y.name) === q || (y.aliases || []).some((a) => normStd(a) === q)) : null;
    info.textContent = x && x.description ? x.description : '';
    info.hidden = !info.textContent;
  };
  input.addEventListener('input', showInfo);
  input.addEventListener('change', showInfo);
  showInfo();
  input.addEventListener('input', draw);
  input.addEventListener('focus', draw);
  input.addEventListener('blur', () => setTimeout(() => { box.hidden = true; }, 150));
  input.addEventListener('keydown', (ev) => {
    if (box.hidden) return;
    if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp') {
      ev.preventDefault();
      active = (active + (ev.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
      mark();
    } else if (ev.key === 'Enter' && active >= 0) {
      ev.preventDefault(); ev.stopPropagation(); pick(items[active].x);
    } else if (ev.key === 'Escape') { ev.stopPropagation(); box.hidden = true; }
  });
  return h('div', { class: 'stdpick' }, input, box, info);
}

function sideSelect(value) {
  return h('select', { 'aria-label': 'side' }, ['plug', 'socket', 'neutral'].map((k) => h('option', { value: k, text: sideText(k), selected: k === value })));
}

async function formView(o) {
  const editing = !!o.id;
  const e = editing ? await api('GET', '/api/entries/' + o.id) : { kind: o.kind, name: '', label: '', code: o.code || '', category: '', tags: [], quantity: null, unit: '', props: [], notes: '', description: '', path: [] };
  if (!KIND[e.kind]) throw new Error('unknown kind');
  const isItem = e.kind === 'item';
  // items are instances of a type: the selected existing type, or a new one described by the type fields
  let selType = null;
  if (isItem && editing && e.type_id) selType = await api('GET', '/api/types/' + e.type_id);
  if (isItem && !editing && o.type) selType = await api('GET', '/api/types/' + o.type).catch(() => null);
  if (selType) e.name = selType.name;
  const voc = await getVocab();
  let parent = null; // {id, name, path}
  if (!editing && o.parent) {
    const p = await api('GET', '/api/entries/' + o.parent);
    parent = { id: p.id, label: pathText(p.path.concat([{ name: p.name }])) };
  }
  // a new item can belong to another item right away: it then goes where that item is
  let main = null; // {id, name, label}
  if (!editing && e.kind === 'item' && o.goes) {
    const m = await api('GET', '/api/entries/' + o.goes).catch(() => null);
    if (m && m.kind === 'item' && !m.belongs_to) main = { id: m.id, name: m.name + (m.label ? ' · ' + m.label : ''), label: pathText(m.path), src: m };
  }
  const isLoc = e.kind === 'site' || e.kind === 'place' || e.kind === 'box';
  const f = {};
  const field = (labelText, input, extra) => {
    if (!input.getAttribute('aria-label')) input.setAttribute('aria-label', labelText);
    return h('div', { class: 'field' }, h('label', { text: labelText }), input, extra || null);
  };
  f.name = h('input', { value: e.name, autocomplete: 'off', required: true, maxlength: '200' });
  const catList = h('datalist', { id: 'cats' }, voc.categories.map((c) => h('option', { value: c })));
  f.category = h('input', { value: e.category, list: 'cats', autocomplete: 'off' });
  const tagList = h('datalist', { id: 'tagl' }, voc.tags.map((c) => h('option', { value: c })));
  f.tags = h('input', { value: e.tags.join(', '), list: 'tagl', autocomplete: 'off' });
  f.code = h('input', { value: e.code || '', autocomplete: 'off', maxlength: '40', placeholder: e.kind === 'box' && !editing ? t('autoCode') : '' });
  f.qmode = h('select', { 'aria-label': t('qtyMode') },
    [['single', t('qmSingle')], ['counted', t('qmCounted')], ['many', t('qmMany')]].map(([v, l]) => h('option', { value: v, text: l })));
  f.qmode.value = e.bulk ? 'many' : (e.quantity !== null && e.quantity !== undefined ? 'counted' : 'single');
  f.quantity = h('input', { type: 'number', min: '0', inputmode: 'numeric', value: e.quantity ?? 1 });
  f.unit = h('input', { value: e.unit || '', placeholder: DE ? 'Stk., m …' : 'pcs, m …', maxlength: '20' });
  f.description = h('textarea', { rows: '2' }); f.description.value = e.description || '';
  f.notes = h('textarea', { rows: '2' }); f.notes.value = e.notes || '';
  f.label = h('input', { value: e.label || '', autocomplete: 'off', maxlength: '80', placeholder: t('labelPh') });
  // new items can be marked "in use" right away, with what for
  f.inUse = h('input', { type: 'checkbox' });
  f.useNote = h('input', { autocomplete: 'off', maxlength: '200', placeholder: t('inUseNote'), 'aria-label': t('inUseNote') });
  const usePick = isItem && !editing ? await projectPicker() : null;
  const useBox = h('div', {}, h('label', { class: 'check' }, f.inUse, t('inUseNow')), usePick ? usePick.el : null, f.useNote);
  const syncUse = () => { f.useNote.hidden = !f.inUse.checked; if (usePick) usePick.el.hidden = !f.inUse.checked; };
  f.inUse.addEventListener('change', () => { syncUse(); if (f.inUse.checked) f.useNote.focus(); });
  syncUse();
  f.direct = h('input', { type: 'checkbox', checked: !!e.direct });
  f.kind = h('select', {}, ['place', 'box', 'item'].map((k) => h('option', { value: k, text: t(k), selected: k === e.kind })));

  const qtyFields = h('div', { class: 'qtyrow' }, field(t('quantity'), f.quantity));
  const qtyBox = h('div', {}, h('label', { text: t('qtyMode') }), f.qmode, qtyFields);
  const syncQty = () => { qtyFields.hidden = f.qmode.value !== 'counted'; };
  f.qmode.addEventListener('change', syncQty);
  syncQty();

  const props = h('div', { class: 'props' });
  const addProp = (k, v) => {
    const row = h('div', { class: 'prop' }, h('input', { value: k || '', placeholder: t('key') }), h('input', { value: v || '', placeholder: t('value') }),
      h('button', { class: 'icon-btn', type: 'button', 'aria-label': t('remove'), text: '×', onclick: () => row.remove() }));
    props.append(row);
  };
  e.props.forEach((p) => addProp(p.k, p.v));

  const stds = e.kind === 'item' ? await getStandards() : [];
  const ports = h('div', { class: 'portrows' });
  const addPort = (p) => {
    p = p || { standard: '', side: 'plug', count: 1 };
    const std = h('input', { value: p.standard, placeholder: t('standard'), autocomplete: 'off', 'aria-label': t('standard') });
    const side = sideSelect(p.side);
    const count = h('input', { type: 'number', min: '1', max: '999', value: p.count || 1, 'aria-label': t('count'), inputmode: 'numeric' });
    std.addEventListener('change', () => {
      const v = std.value.trim().toLowerCase();
      const hit = stds.find((x) => x.name.toLowerCase() === v || (x.aliases || []).some((a) => a.toLowerCase() === v));
      if (hit) { std.value = hit.name; if (hit.neutral) side.value = 'neutral'; }
    });
    const row = h('div', { class: 'portrow' }, stdField(std, stds, (x) => { if (x.neutral) side.value = 'neutral'; }), side, count,
      h('button', { class: 'icon-btn', type: 'button', 'aria-label': t('remove'), text: '×', onclick: () => row.remove() }));
    ports.append(row);
    return std;
  };
  (e.ports || []).forEach((p) => addPort(p));

  // photos picked before saving: previews now, upload after the entry exists
  const pending = [];
  const previews = h('div', { class: 'photos' });
  const camera = h('input', { type: 'file', accept: 'image/*', multiple: true, onchange: () => {
    const first = !pending.length;
    for (const file of camera.files) { pending.push(file); previews.append(h('img', { src: URL.createObjectURL(file), alt: '' })); }
    if (first && camera.files.length && isItem && !editing) suggestFromPhoto(camera.files[0]);
    camera.value = '';
  } });

  // parent + suggestions
  const parentText = h('span', { class: 'p' });
  const showParent = () => { parentText.textContent = parent ? parent.label : t('noParent'); parentText.classList.toggle('muted', !parent); };
  showParent();
  const choose = async () => {
    const x = await pickLocation(t('where'), { kindOK: (l) => allowedIn(e.kind, l.kind, l.direct) });
    if (x) { const p = await api('GET', '/api/entries/' + x.id); parent = { id: p.id, label: pathText(p.path.concat([{ name: p.name }])) }; showParent(); }
  };
  const sugBox = h('div', { class: 'suggest' });
  let sugTimer = 0;
  const loadSug = () => {
    clearTimeout(sugTimer);
    sugTimer = setTimeout(async () => {
      if (e.kind !== 'item' || editing) return;
      const name = f.name.value.trim();
      if (name.length < 3 && !f.category.value.trim()) { sugBox.replaceChildren(); return; }
      try {
        const qs = new URLSearchParams({ name, category: f.category.value.trim(), tags: f.tags.value });
        const sg = await api('GET', '/api/suggest?' + qs);
        sugBox.replaceChildren();
        if (!sg.length) return;
        sugBox.append(h('span', { class: 'meta', text: t('suggestions') }));
        for (const s of sg.slice(0, 4)) {
          const label = pathText((s.path || []).concat([{ name: s.name }]));
          sugBox.append(h('button', { type: 'button', class: 'small', onclick: () => { parent = { id: s.id, label }; showParent(); } },
            h('span', {}, h('span', { text: label + (s.code ? ' (' + s.code + ')' : '') }), h('br'), h('span', { class: 'why', text: s.similar.join(', ') }))));
        }
      } catch (_) { /* suggestions are optional */ }
    }, 400);
  };
  for (const k of ['name', 'category', 'tags']) f[k].addEventListener('input', loadSug);

  const form = h('div', { class: 'panel-body form' });
  if (!editing) {
    form.append(h('div', { class: 'photopick filepick' }, h('label', { class: 'btn' }, t('photo'), camera), previews));
  }
  // type picker ("what is it?") for items: searches types by name, description, properties, typos – or a new type
  const typeSection = h('div', { class: 'typefields' });
  const typeCard = h('div', { class: 'typecard' });
  const typeOpts = h('div', { class: 'typeopts list' });
  typeOpts.hidden = true;
  const showType = () => {
    typeCard.replaceChildren();
    typeCard.hidden = !selType;
    typeSection.hidden = !!selType || editing;
    if (!selType) return;
    const bits = [selType.category, (selType.ports || []).map(portLabel).join(', '), selType.unit].filter(Boolean).join(' · ');
    typeCard.append(h('div', { class: 'row' }, h('span', { class: 'badge', text: t('typeT') }), h('b', { text: selType.name }),
      h('span', { class: 'spacer' }), h('a', { class: 'small btn ghost', href: '#/t/' + selType.id, text: t('viewType') })));
    if (bits) typeCard.append(h('div', { class: 'meta', text: bits }));
    if (selType.description) typeCard.append(h('div', { class: 'muted small-text', text: selType.description }));
  };
  let typeTimer = 0, lastTypes = [];
  // a name (and maybe one of the existing types) suggested from the first photo – only filled in on a tap
  const photoSug = h('div', { class: 'suggest photosug' });
  let sugSeq = 0;
  const suggestFromPhoto = async (file) => {
    const me = await getMe();
    if (!me.photo_name) return;
    const my = ++sugSeq;
    photoSug.replaceChildren(h('span', { class: 'meta busyline', text: t('photoSugBusy') }));
    try {
      const fd = new FormData();
      fd.append('photo', await shrinkPhoto(file), 'photo.jpg');
      fd.append('lang', DE ? 'de' : 'en');
      const r = await fetch('/api/name-from-photo', { method: 'POST', body: fd, headers: { 'X-Wohin': '1' }, credentials: 'same-origin' });
      const res = await r.json().catch(() => ({}));
      if (my !== sugSeq) return;
      if (!r.ok || !res.name) { photoSug.replaceChildren(h('span', { class: 'meta', text: t('photoSugNone') + (res.error ? ' – ' + res.error : '') })); return; }
      photoSug.replaceChildren();
      if (res.type) {
        photoSug.append(h('button', { type: 'button', class: 'small', onclick: async () => {
          try { pickType(await api('GET', '/api/types/' + res.type.id)); photoSug.replaceChildren(); } catch (err) { fail(err); }
        } }, h('span', {}, h('span', { text: t('photoSugType') + ': ' + res.type.name }), h('br'),
          h('span', { class: 'why', text: [res.type.category, res.type.items ? res.type.items + '× ' + t('photoSugHave') : '', t('take')].filter(Boolean).join(' · ') }))));
      }
      if (!res.type || res.type.name.toLowerCase() !== res.name.toLowerCase()) {
        const nameBtn = h('button', { type: 'button', class: 'small', onclick: () => {
          f.name.value = res.name;
          if (selType && selType.name.toLowerCase() !== res.name.toLowerCase()) { selType = null; showType(); }
          loadSug();
          nameBtn.remove();
        } }, h('span', {}, h('span', { text: t('photoSugName') + ': ' + res.name }), h('br'), h('span', { class: 'why', text: t('take') })));
        photoSug.append(nameBtn);
      }
      // the thing's ports (known standards only) – into the ports list of the new type, on a tap
      const sugPorts = (res.ports || []).filter((p) => p.standard);
      let portsBtn = null;
      if (sugPorts.length) {
        portsBtn = h('button', { type: 'button', class: 'small', onclick: () => {
          const have = new Set([...ports.querySelectorAll('.portrow')].map((r) => (r.querySelector('input').value.trim().toLowerCase() + '|' + r.querySelector('select').value)));
          for (const p of sugPorts) {
            if (have.has(p.standard.toLowerCase() + '|' + p.side)) continue;
            const empty = [...ports.querySelectorAll('.portrow')].find((r) => !r.querySelector('input').value.trim());
            if (empty) empty.remove();
            addPort(p);
          }
          toast(t('portsAdded') + ': ' + sugPorts.map(portLabel).join(', '));
          portsBtn.remove();
        } }, h('span', {}, h('span', { text: t('photoSugPorts') + ': ' + sugPorts.map(portLabel).join(', ') }), h('br'), h('span', { class: 'why', text: t('take') })));
        photoSug.append(portsBtn);
      }
    } catch (err) {
      if (my === sugSeq) photoSug.replaceChildren(h('span', { class: 'meta', text: t('photoSugNone') }));
    }
  };
  const pickType = (x) => { selType = x; f.name.value = x ? x.name : f.name.value; typeOpts.hidden = true; showType(); loadSug(); };
  const loadTypes = () => {
    clearTimeout(typeTimer);
    typeTimer = setTimeout(async () => {
      const q = f.name.value.trim();
      try { lastTypes = await api('GET', '/api/types?limit=8&q=' + encodeURIComponent(q)); } catch (_) { lastTypes = []; }
      typeOpts.replaceChildren();
      for (const x of lastTypes) {
        const sub = [x.category, x.via ? t('viaItem') + ': ' + x.via : (x.instances ? x.instances + '× ' + (x.where || [])[0] : t('noInstances'))].filter(Boolean).join(' · ');
        typeOpts.append(h('div', { class: 'li pick', role: 'button', tabindex: '0', onmousedown: (ev) => { ev.preventDefault(); pickType(x); } },
          thumb({ thumb: x.thumb, kind: 'item' }), h('span', { class: 'main' }, h('span', { class: 'name', text: x.name }), h('span', { class: 'sub', text: sub }))));
      }
      if (q && !lastTypes.some((x) => x.name.toLowerCase() === q.toLowerCase()) && !editing) {
        typeOpts.append(h('div', { class: 'li pick newtype', role: 'button', tabindex: '0', onmousedown: (ev) => { ev.preventDefault(); pickType(null); f.category.focus(); } },
          h('span', { class: 'main' }, h('span', { class: 'name', text: '+ ' + t('newTypeNamed') + ': „' + q + '“' }))));
      }
      typeOpts.hidden = !typeOpts.children.length || document.activeElement !== f.name;
    }, 180);
  };
  if (isItem) {
    f.name.placeholder = t('typePh');
    f.name.setAttribute('autocomplete', 'off');
    f.name.addEventListener('input', () => {
      if (selType && f.name.value.trim().toLowerCase() !== selType.name.toLowerCase()) { selType = null; showType(); }
      loadTypes();
    });
    f.name.addEventListener('focus', loadTypes);
    f.name.addEventListener('blur', () => setTimeout(() => { typeOpts.hidden = true; }, 150));
    form.append(h('div', { class: 'field typepick' }, h('label', { text: t('whatIsIt') }), f.name, typeOpts, photoSug), typeCard);
    form.append(field(t('labelPh').split(' (')[0], f.label));
  } else {
    form.append(field(t('name'), f.name));
  }
  if (!editing && isItem) {
    const mainText = h('span', { class: 'p' });
    const clear = h('button', { type: 'button', class: 'small ghost', text: '×', 'aria-label': t('detach') });
    const whereField = h('div', { class: 'field' });
    const showMain = () => {
      mainText.textContent = main ? main.name : t('noMain');
      mainText.classList.toggle('muted', !main);
      clear.hidden = !main;
      whereField.hidden = !!main;
      mainWhere.hidden = !main;
      mainWhere.textContent = main ? t('whereMain') + ': ' + main.label : '';
    };
    const mainWhere = h('p', { class: 'meta' });
    clear.addEventListener('click', () => { main = null; showMain(); });
    const pickMain = async () => {
      const m = await pickItem(t('pickMain'), []);
      if (!m) return;
      main = { id: m.id, name: m.name + (m.label ? ' · ' + m.label : ''), label: pathText(m.path), src: m };
      showMain();
    };
    form.append(h('div', { class: 'field' }, h('label', { text: t('belongsOpt') }),
      h('div', { class: 'parentbox' }, mainText, clear, h('button', { type: 'button', class: 'small', text: t('choose'), onclick: pickMain })), mainWhere));
    whereField.append(h('label', { text: t('where') }), h('div', { class: 'parentbox' }, parentText, h('button', { type: 'button', class: 'small', text: t('choose'), onclick: choose })), sugBox);
    form.append(whereField);
    showMain();
  } else if (!editing && e.kind !== 'site') {
    form.append(h('div', { class: 'field' }, h('label', { text: t('where') }), h('div', { class: 'parentbox' }, parentText, h('button', { type: 'button', class: 'small', text: t('choose'), onclick: choose })), sugBox));
  }
  if (editing && e.kind !== 'site') form.append(field(t('changeKind'), f.kind));
  if (e.kind !== 'site') form.append(field(e.kind === 'box' ? t('ownCode') : t('codeOpt'), f.code));
  if (e.kind === 'site') form.append(h('label', { class: 'check field' }, f.direct, t('direct')));
  if (isLoc) form.append(field(t('description'), f.description));
  if (e.kind === 'box') form.append(h('div', { class: 'two' }, field(t('category'), f.category, catList), field(t('tags'), f.tags, tagList)));
  if (isItem) form.append(h('div', { class: 'field' }, qtyBox));
  if (isItem && !editing) form.append(h('div', { class: 'field' }, useBox));
  if (isItem) {
    typeSection.append(h('h3', { class: 'field', text: t('typeFields') }),
      h('div', { class: 'two' }, field(t('category'), f.category, catList), field(t('tags'), f.tags, tagList)),
      field(t('unit'), f.unit),
      field(t('descItem'), f.description),
      h('div', { class: 'field' }, h('label', { text: t('ports') }), ports,
        h('button', { type: 'button', class: 'small ghost', text: '+ ' + t('addPort'), onclick: () => addPort().focus() }), h('p', { class: 'meta', text: t('portsHint') })),
      h('div', { class: 'field' }, h('label', { text: t('props') }), props, h('button', { type: 'button', class: 'small ghost', text: '+ ' + t('addProp'), onclick: () => addProp() })));
    form.append(typeSection);
    showType();
  }
  form.append(field(t('notes'), f.notes));

  const collect = () => {
    const body = { name: f.name.value, description: f.description.value, notes: f.notes.value, code: f.code.value.trim() };
    if (e.kind === 'site') body.direct = f.direct.checked;
    if (e.kind === 'item' || e.kind === 'box') {
      body.category = f.category.value;
      body.tags = f.tags.value.split(',').map((x) => x.trim()).filter(Boolean);
    }
    if (isItem) {
      const item = { label: f.label.value, notes: f.notes.value, code: f.code.value.trim() };
      if (!editing && f.inUse.checked) {
        item.in_use = true; item.in_use_note = f.useNote.value.trim();
        const pv = usePick.value();
        if (pv.project_id) item.in_use_project_id = pv.project_id; else if (pv.project) item.in_use_project = pv.project;
      }
      if (f.qmode.value === 'counted') item.quantity = Math.max(0, parseInt(f.quantity.value || '0', 10));
      if (f.qmode.value === 'many') item.bulk = true;
      const typed = f.name.value.trim();
      if (selType && selType.name.toLowerCase() === typed.toLowerCase()) {
        if (!editing || selType.id !== e.type_id) item.type_id = selType.id;
      } else if (editing) {
        if (typed.toLowerCase() !== (e.name || '').toLowerCase()) item.type_name = typed;
      } else {
        // a new type, described here (or an existing one with this exact name – the server reuses it)
        Object.assign(item, { name: typed, category: f.category.value, description: f.description.value, unit: f.unit.value,
          tags: f.tags.value.split(',').map((x) => x.trim()).filter(Boolean) });
        item.props = Array.from(props.children).map((r) => { const [k, v] = r.querySelectorAll('input'); return { k: k.value, v: v.value }; }).filter((p) => p.k || p.v);
        item.ports = Array.from(ports.children).map((r) => {
          const [std, cnt] = r.querySelectorAll('input');
          return { standard: std.value.trim(), side: r.querySelector('select').value, count: Math.max(1, parseInt(cnt.value || '1', 10)) };
        }).filter((p) => p.standard);
      }
      item.name = item.name || typed;
      return item;
    }
    return body;
  };
  let placeOfNew = null; // where the entry just saved landed (an accessory: its main item's place)
  const save = async (again) => {
    const body = collect();
    if (!body.name.trim()) { f.name.focus(); return; }
    if (isItem && (body.type_id || editing)) delete body.name; // the type carries the name
    try {
      let id;
      if (editing) {
        const patch = Object.assign({}, body);
        if (isItem && f.qmode.value === 'single') { patch.counted = false; patch.bulk = false; delete patch.quantity; }
        if (isItem && f.qmode.value === 'many') { patch.bulk = true; delete patch.quantity; }
        if (e.kind !== 'site') patch.kind = f.kind.value;
        if (e.kind === 'site') delete patch.code;
        const x = await api('PATCH', '/api/entries/' + e.id, patch);
        id = x.id;
      } else {
        if (e.kind !== 'site' && !parent && !main) { toast(t('noParent'), true); return; }
        const nb = Object.assign({ kind: e.kind, parent_id: main ? null : parent ? parent.id : null }, body);
        if (main) {
          nb.goes_with = main.id;
          const j = await joinQuestions(main.src, f.name.value.trim() || t('item'));
          closeDialog();
          if (j === null) return;
          Object.assign(nb, j);
        }
        if (!nb.code) delete nb.code;
        const x = await api('POST', '/api/entries', nb);
        id = x.id;
        placeOfNew = x.parent_id;
        if (pending.length) await uploadPhotos(id, pending, null);
      }
      vocab = null; standardsCache = null;
      if (editing || !isItem || again) toast(t('saved'));
      // the next one starts in the same place, "Gehört zu" empty again (+ Neues on a main item still prefills it)
      if (again) { location.replace(`#/new/${e.kind}?parent=${placeOfNew || (parent ? parent.id : '')}&t=${Date.now()}`); return; }
      if (isItem && !editing && selType === null && o.backToType) { leaveTo('#/t/' + o.backToType); return; }
      if (isItem && !editing) {
        // a new item: back to where it is listed – its place, or for an accessory its main item – with it highlighted
        const where = main ? main.id : placeOfNew;
        if (where) {
          highlightId = id;
          toast(t('createdX').replace('%s', f.name.value.trim()), false, { href: '#/e/' + id, text: t('open') });
          leaveTo('#/e/' + where);
          return;
        }
      }
      leaveTo('#/e/' + id);
    } catch (err) { fail(err); }
  };
  const foot = h('div', { class: 'panel-foot' },
    h('button', { class: 'ghost', text: t('cancel'), onclick: cancelForm }),
    !editing && e.kind !== 'site' ? h('button', { text: t('saveMore'), onclick: () => save(true) }) : null,
    h('button', { class: 'primary', text: t('save'), onclick: () => save(false) }));
  const head = h('div', { class: 'panel-head' }, h('h3', { text: (editing ? t('editOf') + e.name : t('newOf') + t(e.kind)) }));
  render(h('section', { class: 'panel' }, head, form, foot));
  form.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' && ev.target.tagName === 'INPUT' && ev.target.type !== 'file') { ev.preventDefault(); save(false); } });
  if (!editing) setTimeout(() => f.name.focus(), 50);
  loadSug();
}

// ---------- types
function typeRow(x) {
  const sub = [x.category, x.via ? t('viaItem') + ': ' + x.via : (x.instances ? x.instances + '× · ' + (x.where || []).join(' / ') : t('noInstances'))].filter(Boolean).join(' · ');
  return h('a', { class: 'li', href: '#/t/' + x.id }, thumb({ thumb: x.thumb, kind: 'item' }),
    h('span', { class: 'main' }, h('span', { class: 'name', text: x.name }), h('span', { class: 'sub', text: sub })),
    h('span', { class: 'side' }, x.units > x.instances ? h('span', { class: 'meta', text: x.units + (x.unit ? ' ' + x.unit : '') }) : null, h('span', { class: 'badge', text: t('typeT') })));
}

async function typesView() {
  const filter = h('input', { type: 'search', placeholder: t('filter'), autocomplete: 'off', 'aria-label': t('filter') });
  const list = h('div', { class: 'list' });
  let timer = 0;
  const load = async () => {
    const ts = await api('GET', '/api/types?limit=100&q=' + encodeURIComponent(filter.value.trim()));
    list.replaceChildren(...ts.map(typeRow));
    if (!ts.length) list.append(h('div', { class: 'empty-li', text: t('nothing') }));
  };
  filter.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(load, 200); });
  render(panel(h('div', { class: 'panel-head' }, h('h3', { text: t('types') }), h('span', { class: 'spacer' }), filter), list));
  await load();
}

async function typeView(id) {
  const x = await api('GET', '/api/types/' + id);
  document.title = x.name + ' – ' + document.body.dataset.title;
  const head = h('div', { class: 'ehead' }, h('div', { class: 'crumbs' }, h('a', { href: '#/types', text: t('types') })),
    h('div', { class: 'title' }, h('h2', { text: x.name }), h('span', { class: 'badge', text: t('typeT') }),
      h('span', { class: 'meta', text: `${x.instances} ${t('instances')}${x.units > x.instances ? ' · ' + x.units + (x.unit ? ' ' + x.unit : '') : ''}` })));
  const info = [];
  if (x.category) info.push(h('span', { class: 'tag', text: x.category }));
  for (const tg of x.tags) info.push(h('span', { class: 'tag', text: '#' + tg }));
  if (info.length) head.append(h('div', { class: 'row' }, info));
  if (x.description) head.append(h('p', { class: 'desc', text: x.description }));
  if (x.props.length) head.append(h('table', { class: 'kv' }, x.props.map((p) => h('tr', {}, h('td', { text: p.k }), h('td', { text: p.v })))));
  if (x.ports.length) head.append(h('div', { class: 'row' }, h('span', { class: 'meta', text: t('ports') + ':' }),
    x.ports.map((p) => h('a', { class: 'tag porttag', href: `#/connect?fs=${encodeURIComponent(p.standard)}&fd=${p.side}`, text: portLabel(p) }))));
  head.append(h('div', { class: 'actions' },
    h('a', { class: 'btn small', href: '#/edit-type/' + id, text: t('editType') }),
    h('a', { class: 'btn small', href: '#/new/item?type=' + id, text: '+ ' + t('addInstance') }),
    x.ports.length ? h('button', { class: 'small', text: t('whatFits'), onclick: () => typeFitsDialog(x) }) : null,
    h('span', { class: 'spacer' }),
    !x.instances ? h('button', { class: 'small ghost danger', text: t('del'), onclick: async () => {
      if (!confirm(t('confirmDel') + '\n' + x.name)) return;
      try { await api('DELETE', '/api/types/' + id); leaveTo('#/types'); } catch (err) { fail(err); }
    } }) : null));
  const list = h('div', { class: 'list' }, x.items.map((it) => entryRow(it, { showPath: true })));
  if (!x.items.length) list.append(h('div', { class: 'empty-li', text: t('noInstances') }));
  render(h('section', { class: 'panel' }, head), panel(h('div', { class: 'panel-head' }, h('h3', { text: t('instances') }), h('span', { class: 'meta', text: String(x.items.length) })), list));
}

async function typeFitsDialog(x) {
  const pf = await api('GET', `/api/types/${x.id}/fits`).catch((err) => { fail(err); return null; });
  if (!pf) return;
  const body = h('div', {});
  for (const y of pf) {
    body.append(h('h3', { class: 'field', text: portLabel(y.port) }));
    const list = h('div', { class: 'list' }, y.fits.map((f) => entryRow(f, { showPath: true })));
    if (!y.fits.length) list.append(h('div', { class: 'empty-li', text: t('fitsNone') }));
    body.append(list);
  }
  openDialog(t('whatFits') + ' – ' + x.name, body);
}

async function typeEditView(id) {
  const [x, voc, stds] = await Promise.all([api('GET', '/api/types/' + id), getVocab(), getStandards()]);
  const field = (labelText, input, extra) => { input.setAttribute('aria-label', labelText); return h('div', { class: 'field' }, h('label', { text: labelText }), input, extra || null); };
  const name = h('input', { value: x.name, maxlength: '200', autocomplete: 'off' });
  const category = h('input', { value: x.category || '', list: 'cats2', autocomplete: 'off' });
  const tags = h('input', { value: x.tags.join(', '), list: 'tags2', autocomplete: 'off' });
  const unit = h('input', { value: x.unit || '', maxlength: '20', placeholder: DE ? 'Stk., m …' : 'pcs, m …' });
  const desc = h('textarea', { rows: '3' }); desc.value = x.description || '';
  const pe = portsEditor(stds, x.ports);
  const pr = propsEditor(x.props);
  const form = h('div', { class: 'panel-body form' }, h('p', { class: 'meta', text: t('sharedHint') + ` (${x.instances})` }),
    field(t('name'), name),
    h('div', { class: 'two' }, field(t('category'), category, h('datalist', { id: 'cats2' }, voc.categories.map((c) => h('option', { value: c })))),
      field(t('tags'), tags, h('datalist', { id: 'tags2' }, voc.tags.map((c) => h('option', { value: c }))))),
    field(t('unit'), unit), field(t('descItem'), desc),
    h('div', { class: 'field' }, h('label', { text: t('ports') }), pe.el), h('div', { class: 'field' }, h('label', { text: t('props') }), pr.el));
  const save = async () => {
    try {
      await api('PATCH', '/api/types/' + id, { name: name.value, category: category.value, tags: tags.value.split(',').map((v) => v.trim()).filter(Boolean),
        unit: unit.value, description: desc.value, ports: pe.value(), props: pr.value() });
      vocab = null; standardsCache = null; toast(t('saved')); leaveTo('#/t/' + id);
    } catch (err) { fail(err); }
  };
  render(h('section', { class: 'panel' }, h('div', { class: 'panel-head' }, h('h3', { text: t('editType') + ': ' + x.name })), form,
    h('div', { class: 'panel-foot' }, h('button', { class: 'ghost', text: t('cancel'), onclick: cancelForm }), h('button', { class: 'primary', text: t('save'), onclick: save }))));
}

// reusable editors for ports and properties
function portsEditor(stds, initial) {
  const rows = h('div', { class: 'portrows' });
  const add = (p) => {
    p = p || { standard: '', side: 'plug', count: 1 };
    const std = h('input', { value: p.standard, placeholder: t('standard'), autocomplete: 'off', 'aria-label': t('standard') });
    const side = sideSelect(p.side);
    const count = h('input', { type: 'number', min: '1', max: '999', value: p.count || 1, 'aria-label': t('count'), inputmode: 'numeric' });
    std.addEventListener('change', () => {
      const v = std.value.trim().toLowerCase();
      const hit = stds.find((y) => y.name.toLowerCase() === v || (y.aliases || []).some((a) => a.toLowerCase() === v));
      if (hit) { std.value = hit.name; if (hit.neutral) side.value = 'neutral'; }
    });
    const row = h('div', { class: 'portrow' }, stdField(std, stds, (x) => { if (x.neutral) side.value = 'neutral'; }), side, count, h('button', { class: 'icon-btn', type: 'button', 'aria-label': t('remove'), text: '×', onclick: () => row.remove() }));
    rows.append(row);
    return std;
  };
  (initial || []).forEach((p) => add(p));
  const el = h('div', {}, rows, h('button', { type: 'button', class: 'small ghost', text: '+ ' + t('addPort'), onclick: () => add().focus() }), h('p', { class: 'meta', text: t('portsHint') }));
  const value = () => Array.from(rows.children).map((r) => {
    const [std, cnt] = r.querySelectorAll('input');
    return { standard: std.value.trim(), side: r.querySelector('select').value, count: Math.max(1, parseInt(cnt.value || '1', 10)) };
  }).filter((p) => p.standard);
  return { el, value };
}

function propsEditor(initial) {
  const rows = h('div', { class: 'props' });
  const add = (k, v) => {
    const row = h('div', { class: 'prop' }, h('input', { value: k || '', placeholder: t('key') }), h('input', { value: v || '', placeholder: t('value') }),
      h('button', { class: 'icon-btn', type: 'button', 'aria-label': t('remove'), text: '×', onclick: () => row.remove() }));
    rows.append(row);
  };
  (initial || []).forEach((p) => add(p.k, p.v));
  const el = h('div', {}, rows, h('button', { type: 'button', class: 'small ghost', text: '+ ' + t('addProp'), onclick: () => add() }));
  const value = () => Array.from(rows.children).map((r) => { const [k, v] = r.querySelectorAll('input'); return { k: k.value, v: v.value }; }).filter((p) => p.k || p.v);
  return { el, value };
}

// ---------- in use / lend
// how many units of an item are free (not lent, not in use)
function freeUnits(e) {
  if (e.bulk) return 0; // loose stock is never taken out piece by piece
  const lent = (e.loans || []).reduce((n, l) => n + (l.quantity || 1), 0);
  const used = (e.uses || []).reduce((n, u) => n + (u.quantity || 1), 0);
  if (e.quantity === null || e.quantity === undefined) return lent || used ? 0 : 1;
  return e.quantity - lent - used;
}

// the built-in project shows in the UI language unless it was renamed
function projectName(p) {
  const n = p.project !== undefined ? p.project : p.name;
  return p.builtin && (!n || n === 'With me / on the go') ? t('withMeProject') : n;
}

// a project select: none, the built-in one, active projects, or a new one typed inline
async function projectPicker(preselect) {
  const ps = await api('GET', '/api/projects').catch(() => []);
  const sel = h('select', { 'aria-label': t('project') }, h('option', { value: '', text: '– ' + t('noProject') + ' –' }),
    ps.map((p) => h('option', { value: String(p.id), text: projectName(p), selected: preselect === p.id })),
    h('option', { value: 'new', text: t('newProject') }));
  const name = h('input', { placeholder: t('projectName'), maxlength: '80', autocomplete: 'off', 'aria-label': t('projectName') });
  name.hidden = true;
  sel.addEventListener('change', () => { name.hidden = sel.value !== 'new'; if (!name.hidden) name.focus(); });
  const el = h('div', { class: 'projpick' }, sel, name);
  const value = () => (sel.value === 'new' ? { project: name.value.trim() } : sel.value ? { project_id: +sel.value } : {});
  return { el, value };
}

async function inUseDialog(e) {
  const pick = await projectPicker();
  const counted = e.quantity !== null && e.quantity !== undefined;
  const free = freeUnits(e);
  const qty = counted ? h('input', { type: 'number', min: '1', max: String(free), value: String(free), inputmode: 'numeric', 'aria-label': t('quantity') }) : null;
  const note = h('input', { placeholder: t('inUseNote'), maxlength: '200', 'aria-label': t('inUseNote') });
  const accs = accessoryCheck(e);
  const save = async () => {
    const body = Object.assign({ note: note.value }, pick.value());
    if (qty) body.quantity = parseInt(qty.value || '0', 10);
    if (accs) body.with_accessories = accs.value();
    try { const r = await api('POST', `/api/entries/${e.id}/uses`, body); closeDialog(); alongToast(r); route(); } catch (err) { fail(err); }
  };
  const form = h('div', { class: 'form' },
    h('div', { class: 'field' }, h('label', { text: t('project') }), pick.el),
    qty ? h('div', { class: 'field' }, h('label', { text: `${t('quantity')} (${free} ${t('avail')})` }), qty) : null,
    h('div', { class: 'field' }, h('label', { text: t('lendNote') }), note),
    accs ? accs.el : null,
    h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'primary small', text: t('save'), onclick: save })));
  form.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' && ev.target.tagName === 'INPUT') { ev.preventDefault(); save(); } });
  openDialog(t('inUse') + ' – ' + e.name, form);
}

// move part of a counted item elsewhere (merging into a matching entry there)
async function moveSomeDialog(e) {
  const free = freeUnits(e);
  const qty = h('input', { type: 'number', min: '1', max: String(free), value: '1', inputmode: 'numeric', 'aria-label': t('quantity') });
  const useBox = h('input', { type: 'checkbox' });
  const pick = await projectPicker();
  const note = h('input', { placeholder: t('inUseNote'), maxlength: '200', 'aria-label': t('inUseNote') });
  const useFields = h('div', { class: 'field' }, pick.el, note);
  useFields.hidden = true;
  useBox.addEventListener('change', () => { useFields.hidden = !useBox.checked; });
  const go = async () => {
    const n = parseInt(qty.value || '0', 10);
    if (!(n >= 1 && n <= free)) { qty.focus(); return; }
    const body = { quantity: n };
    if (useBox.checked) Object.assign(body, { in_use: true, note: note.value.trim() }, pick.value());
    const to = await pickLocation(t('moveTo'), { kindOK: (l) => allowedIn('item', l.kind, l.direct) && l.id !== e.parent_id });
    if (!to) return;
    try {
      const r = await api('POST', `/api/entries/${e.id}/move-quantity`, Object.assign(body, { to: to.id }));
      toast(t('movedSome').replace('%n', n).replace('%p', to.name || '') + ' · ' + (r.merged ? t('mergedInto') : t('newThere')));
      if (r.source_empty && confirm(t('emptyDelQ').replace('%s', e.name))) {
        await api('DELETE', '/api/entries/' + e.id);
        leaveTo(e.parent_id ? '#/e/' + e.parent_id : '#/');
        return;
      }
      route();
    } catch (err) { fail(err); }
  };
  openDialog(t('moveSomeT') + ' – ' + e.name, h('div', { class: 'form' },
    h('p', { class: 'muted', text: t('moveSomeHint') }),
    h('div', { class: 'field' }, h('label', { text: `${t('quantity')} (${free} ${t('avail')})` }), qty),
    h('label', { class: 'check field' }, useBox, ' ' + t('inUseRightAway')), useFields,
    h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'primary small', text: t('pickPlace'), onclick: go }))));
  setTimeout(() => qty.select(), 50);
}

// ---------- projects
function projectRow(p) {
  const sub = [p.builtin ? t('builtinHint') : p.status === 'finished' ? t('finished') : null, p.description].filter(Boolean).join(' · ');
  return h('a', { class: 'li' + (p.status === 'finished' ? ' off' : ''), href: '#/p/' + p.id },
    h('span', { class: 'main' }, h('span', { class: 'name', text: projectName(p) }), sub ? h('span', { class: 'sub', text: sub }) : null),
    h('span', { class: 'side' }, p.open ? h('span', { class: 'tag busy', text: p.open + ' ' + t('inUse') }) : null));
}

async function projectsView(all) {
  const ps = await api('GET', '/api/projects' + (all ? '?all=1' : ''));
  const name = h('input', { placeholder: t('projectName'), maxlength: '80', autocomplete: 'off', 'aria-label': t('projectName') });
  name.classList.add('spacer');
  const add = async () => {
    if (!name.value.trim()) { name.focus(); return; }
    try { const p = await api('POST', '/api/projects', { name: name.value }); location.hash = '#/p/' + p.id; } catch (err) { fail(err); }
  };
  name.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); add(); } });
  render(panel(h('div', { class: 'panel-head' }, h('h3', { text: t('projects') }), h('span', { class: 'spacer' }),
    h('a', { class: 'btn small ghost', href: all ? '#/projects' : '#/projects?all=1', text: all ? t('active') : t('showFinished') })),
  h('div', { class: 'list' }, ps.map(projectRow)),
  h('div', { class: 'panel-foot' }, name, h('button', { class: 'primary small', text: t('newProject').replace('…', '').replace('+ ', ''), onclick: add }))));
}

async function projectView(id) {
  const p = await api('GET', '/api/projects/' + id);
  document.title = projectName(p) + ' – ' + document.body.dataset.title;
  const head = h('div', { class: 'ehead' }, h('div', { class: 'crumbs' }, h('a', { href: '#/projects', text: t('projects') })),
    h('div', { class: 'title' }, h('h2', { text: projectName(p) }), h('span', { class: 'badge', text: p.status === 'finished' ? t('finished') : t('project') })));
  if (p.builtin) head.append(h('p', { class: 'desc', text: t('builtinHint') }));
  if (p.description) head.append(h('p', { class: 'desc', text: p.description }));
  const editDialog = () => {
    const n = h('input', { value: p.name, maxlength: '80', 'aria-label': t('projectName') });
    const d = h('textarea', { rows: '3', 'aria-label': t('descriptionOpt') }); d.value = p.description || '';
    openDialog(t('edit'), h('div', { class: 'form' }, h('div', { class: 'field' }, h('label', { text: t('projectName') }), n),
      h('div', { class: 'field' }, h('label', { text: t('descriptionOpt') }), d),
      h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'primary small', text: t('save'), onclick: async () => {
        try { await api('PATCH', '/api/projects/' + id, { name: n.value, description: d.value }); closeDialog(); route(); } catch (err) { fail(err); }
      } }))));
  };
  const finish = () => openDialog(t('finishProject') + ' – ' + projectName(p), h('div', {}, h('p', { class: 'muted', text: t('finishQ') }),
    h('div', { class: 'morelist' },
      h('button', { class: 'block primary', text: t('finishRelease'), onclick: async () => { try { await api('POST', `/api/projects/${id}/finish`, { release: true }); closeDialog(); route(); } catch (err) { fail(err); } } }),
      h('button', { class: 'block', text: t('finishKeep'), onclick: async () => { try { await api('POST', `/api/projects/${id}/finish`, { release: false }); closeDialog(); route(); } catch (err) { fail(err); } } }))));
  head.append(h('div', { class: 'actions' },
    h('button', { class: 'small', text: t('edit'), onclick: editDialog }),
    !p.builtin && p.status === 'active' ? h('button', { class: 'small', text: t('finishProject'), onclick: finish }) : null,
    p.status === 'finished' ? h('button', { class: 'small', text: t('reopen'), onclick: async () => { try { await api('PATCH', '/api/projects/' + id, { status: 'active' }); route(); } catch (err) { fail(err); } } }) : null,
    h('span', { class: 'spacer' }),
    !p.builtin && !p.open && !p.past ? h('button', { class: 'small ghost danger', text: t('del'), onclick: async () => {
      if (!confirm(t('confirmDel'))) return;
      try { await api('DELETE', '/api/projects/' + id); leaveTo('#/projects'); } catch (err) { fail(err); }
    } }) : null));
  const useRow = (u, open) => {
    const row = entryRow(u.entry, { showPath: true });
    const bits = [u.quantity !== null && u.quantity !== undefined ? u.quantity + '×' : null, t('sinceW') + ' ' + fmtDate(u.since), u.ended ? '→ ' + fmtDate(u.ended) : null, u.note].filter(Boolean).join(' · ');
    row.querySelector('.main').append(h('span', { class: 'sub', text: bits }));
    if (open) {
      row.querySelector('.side').prepend(h('button', { class: 'small ghost', text: t('endUse'), onclick: async (ev) => {
        ev.preventDefault(); ev.stopPropagation();
        try { await api('POST', `/api/uses/${u.id}/end`); route(); } catch (err) { fail(err); }
      } }));
    }
    return row;
  };
  const now = h('div', { class: 'list' }, p.uses.map((u) => useRow(u, true)));
  if (!p.uses.length) now.append(h('div', { class: 'empty-li', text: t('nothingUsed') }));
  const kids = [h('section', { class: 'panel' }, head), panel(h('div', { class: 'panel-head' }, h('h3', { text: t('usedNow') }), h('span', { class: 'meta', text: String(p.uses.length) })), now)];
  if (p.was.length) kids.push(panel(h('div', { class: 'panel-head' }, h('h3', { text: t('usedBefore') }), h('span', { class: 'meta', text: String(p.was.length) })), h('div', { class: 'list' }, p.was.map((u) => useRow(u, false)))));
  render(...kids);
}

async function lendDialog(e) {
  const holders = await api('GET', '/api/holders').catch(() => []);
  const who = h('input', { placeholder: t('lendTo'), list: 'holders', autocomplete: 'off', maxlength: '80', 'aria-label': t('lendTo') });

  const lentNow = (e.loans || []).reduce((n, l) => n + (l.quantity || 0), 0);
  const counted = e.quantity !== null && e.quantity !== undefined;
  const qty = counted ? h('input', { type: 'number', min: '1', max: String(e.quantity - lentNow), value: String(e.quantity - lentNow), inputmode: 'numeric', 'aria-label': t('quantity') }) : null;
  const due = h('input', { type: 'date', 'aria-label': t('dueDate') });
  const note = h('input', { placeholder: t('lendNote'), maxlength: '500', 'aria-label': t('lendNote') });
  const accs = e.kind === 'item' ? accessoryCheck(e) : null;
  const save = async () => {
    if (!who.value.trim()) { who.focus(); return; }
    const body = { holder: who.value, due: due.value, note: note.value };
    if (qty) body.quantity = parseInt(qty.value || '0', 10);
    if (accs) body.with_accessories = accs.value();
    try { const r = await api('POST', `/api/entries/${e.id}/loans`, body); closeDialog(); alongToast(r); route(); } catch (err) { fail(err); }
  };
  const form = h('div', { class: 'form' },
    h('div', { class: 'field' }, h('label', { text: t('lendTo') }), h('div', { class: 'row' }, who), h('datalist', { id: 'holders' }, holders.map((x) => h('option', { value: x })))),
    qty ? h('div', { class: 'field' }, h('label', { text: `${t('quantity')} (${e.quantity - lentNow} ${t('avail')})` }), qty) : null,
    h('div', { class: 'field' }, h('label', { text: t('dueDate') }), due),
    h('div', { class: 'field' }, h('label', { text: t('lendNote') }), note),
    accs ? accs.el : null,
    h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'primary small', text: t('save'), onclick: save })));
  who.classList.add('spacer');
  form.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' && ev.target.tagName === 'INPUT') { ev.preventDefault(); save(); } });
  openDialog(t('lend').replace('…', '') + ' – ' + e.name, form);
  setTimeout(() => who.focus(), 50);
}

// ---------- what fits / connect
async function fitsDialog(e) {
  const pf = await api('GET', `/api/entries/${e.id}/fits`).catch((err) => { fail(err); return null; });
  if (!pf) return;
  const body = h('div', {});
  for (const x of pf) {
    body.append(h('h3', { class: 'field', text: portLabel(x.port) }));
    const list = h('div', { class: 'list' }, x.fits.map((f) => entryRow(f, { showPath: true })));
    if (!x.fits.length) list.append(h('div', { class: 'empty-li', text: t('fitsNone') }));
    body.append(list);
  }
  openDialog(t('whatFits') + ' – ' + e.name, body);
}

async function connectView(params) {
  const [stds, sites] = await Promise.all([getStandards(), api('GET', '/api/entries')]);
  const fs = h('input', { value: params.get('fs') || '', placeholder: t('standard'), autocomplete: 'off', 'aria-label': t('from') });
  const fd = sideSelect(params.get('fd') || 'socket');
  const tsI = h('input', { value: params.get('ts') || '', placeholder: t('standard'), autocomplete: 'off', 'aria-label': t('to') });
  const td = sideSelect(params.get('td') || 'socket');
  const site = h('select', { 'aria-label': t('preferSite') }, h('option', { value: '', text: t('anySite') }), sites.map((x) => h('option', { value: x.id, text: x.name })));
  const lastSite = localStorage.getItem('wohin.site');
  if (lastSite) site.value = lastSite;
  const results = h('div', { class: 'panel-body' });
  const run = async () => {
    if (!fs.value.trim() || !tsI.value.trim()) return;
    localStorage.setItem('wohin.site', site.value);
    history.replaceState(null, '', `#/connect?fs=${encodeURIComponent(fs.value.trim())}&fd=${fd.value}&ts=${encodeURIComponent(tsI.value.trim())}&td=${td.value}`);
    results.replaceChildren(h('p', { class: 'muted pulsing', text: t('loading') }));
    try {
      const qs = new URLSearchParams({ from_standard: fs.value.trim(), from_side: fd.value, to_standard: tsI.value.trim(), to_side: td.value, site: site.value });
      const conns = await api('GET', '/api/connect?' + qs);
      results.replaceChildren();
      if (!conns.length) { results.append(h('p', { class: 'muted', text: t('noChain') })); return; }
      if (conns.length === 1 && !conns[0].pieces.length) { results.append(h('p', { text: t('direct') })); return; }
      conns.forEach((c, i) => {
        results.append(h('h3', { class: i ? 'field' : null, text: `${t('option')} ${i + 1} · ${c.pieces.length} ${t('pieces')}${c.off_site ? ' · ' + c.off_site + ' ' + t('otherSite') : ''}${c.busy ? ' · ' + c.busy + ' ' + t('busyHint') : ''}` }));
        results.append(h('div', { class: 'list' }, c.pieces.map((p) => {
          const row = entryRow(p, { showPath: true });
          row.querySelector('.main').append(h('span', { class: 'sub', text: `${t('via')}: ${portLabel(p.in)} → ${t('out')}: ${portLabel(p.out)}${p.in_use && p.in_use_note ? ' · ' + t('inUse') + ': ' + p.in_use_note : ''}` }));
          return row;
        })));
      });
    } catch (err) { results.replaceChildren(h('p', { class: 'muted', text: err.message })); }
  };
  const form = h('div', { class: 'panel-body form' }, h('p', { class: 'muted', text: t('connectHint') }),
    h('div', { class: 'field' }, h('label', { text: t('from') }), h('div', { class: 'portrow two-col' }, stdField(fs, stds), fd)),
    h('div', { class: 'field' }, h('label', { text: t('to') }), h('div', { class: 'portrow two-col' }, stdField(tsI, stds), td)),
    h('div', { class: 'field' }, h('label', { text: t('preferSite') }), site));
  const foot = h('div', { class: 'panel-foot' }, h('button', { class: 'primary', text: t('find'), onclick: run }));
  form.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); run(); } });
  render(h('section', { class: 'panel overflow-ok' }, h('div', { class: 'panel-head' }, h('h3', { text: t('connect') })), form, foot), panel(t('resultsTitle'), results));
  if (fs.value && tsI.value) run();
}

// ---------- settings
async function settingsView() {
  const [me, clients, tokens] = await Promise.all([api('GET', '/api/me'), api('GET', '/api/clients'), api('GET', '/api/tokens')]);
  const url = me.public_url + '/mcp';
  const urlCode = h('code', { text: url });
  const mcp = panel(t('mcp'), h('div', { class: 'panel-body' },
    h('div', { class: 'mcpurl' }, urlCode, h('button', { class: 'small', text: t('copy'), onclick: () => navigator.clipboard.writeText(url).then(() => toast(t('copied'))) })),
    h('p', { class: 'muted', text: t('mcpText').replace('<URL>', url) }),
    h('h3', { class: 'field', text: t('clients') }),
    clients.length ? h('div', { class: 'list' }, clients.map((c) => h('div', { class: 'li' },
      h('span', { class: 'main' }, h('span', { class: 'name', text: c.name }), h('span', { class: 'sub', text: `${c.tokens} tokens · ${t('lastUsed')} ${c.last_used ? ago(c.last_used) : '–'}` })),
      h('button', { class: 'small ghost danger', text: t('revoke'), onclick: async () => {
        if (!confirm(t('revoke') + ': ' + c.name + '?')) return;
        try { await api('DELETE', '/api/clients/' + encodeURIComponent(c.client_id)); route(); } catch (err) { fail(err); }
      } })))) : h('p', { class: 'muted', text: t('noClients') })));
  const tName = h('input', { placeholder: t('tokName'), maxlength: '80', 'aria-label': t('tokName') });
  tName.classList.add('spacer');
  const tScope = h('select', { 'aria-label': 'scope' }, h('option', { value: 'read', text: t('scopeRead') }), h('option', { value: 'write', text: t('scopeWrite') }));
  const tExp = h('select', { 'aria-label': t('expires') }, h('option', { value: '0', text: t('expNever') }),
    ['30', '90', '365'].map((d) => h('option', { value: d, text: d + ' ' + t('expDays') })));
  const createTok = async () => {
    if (!tName.value.trim()) { tName.focus(); return; }
    try {
      const x = await api('POST', '/api/tokens', { name: tName.value, scope: tScope.value, expires_days: parseInt(tExp.value, 10) });
      const code = h('code', { text: x.token });
      openDialog(x.name, h('div', {}, h('p', { class: 'muted', text: t('tokOnce') }), h('div', { class: 'mcpurl' }, code,
        h('button', { class: 'small', text: t('copy'), onclick: () => navigator.clipboard.writeText(x.token).then(() => toast(t('copied'))) }))));
      onDialogClosed(() => route());
    } catch (err) { fail(err); }
  };
  const tokPanel = panel(t('tokens'), h('div', { class: 'panel-body' },
    h('p', { class: 'muted', text: t('tokensText') }),
    tokens.length ? h('div', { class: 'list' }, tokens.map((x) => h('div', { class: 'li' },
      h('span', { class: 'main' }, h('span', { class: 'name', text: x.name }),
        h('span', { class: 'sub', text: `${x.scope === 'write' ? t('scopeWrite') : t('scopeRead')} · ${t('created')} ${ago(x.created)} · ${t('lastUsed')} ${x.last_used ? ago(x.last_used) : '–'} · ${t('expires')} ${x.expires ? new Date(x.expires * 1000).toLocaleDateString(DE ? 'de-DE' : undefined) : t('never')}` })),
      h('button', { class: 'small ghost danger', text: t('revoke'), onclick: async () => {
        if (!confirm(t('revoke') + ': ' + x.name + '?')) return;
        try { await api('DELETE', '/api/tokens/' + encodeURIComponent(x.id)); route(); } catch (err) { fail(err); }
      } })))) : h('p', { class: 'muted', text: t('noTokens') }),
    h('div', { class: 'row field' }, tName, tScope, tExp, h('button', { class: 'small primary', text: t('createTok'), onclick: createTok }))));
  const backup = panel(t('backup'), h('div', { class: 'panel-body' },
    h('a', { class: 'btn', href: '/api/export', download: true, text: t('exportJson') }), h('p', { class: 'meta', text: t('exportHint') })));
  const about = h('p', { class: 'empty', 'data-bg': true, text: `${me.title} · ${t('version')} ${me.version}${me.user ? ' · ' + me.user : ''}` });
  render(mcp, tokPanel, backup, about);
}

// ---------- start
// server facts (version, features), fetched once
let meInfo = null;
async function getMe() { if (!meInfo) meInfo = await api('GET', '/api/me').catch(() => ({})); return meInfo; }
// a phone photo is several MB: send a ~1280 px JPEG instead (the server shrinks it again)
async function shrinkPhoto(file) {
  try {
    const bmp = await createImageBitmap(file, { imageOrientation: 'from-image' });
    const k = Math.min(1, 1280 / Math.max(bmp.width, bmp.height));
    const c = document.createElement('canvas');
    c.width = Math.round(bmp.width * k); c.height = Math.round(bmp.height * k);
    c.getContext('2d').drawImage(bmp, 0, 0, c.width, c.height);
    const blob = await new Promise((res) => c.toBlob(res, 'image/jpeg', 0.85));
    return blob || file;
  } catch (_) { return file; }
}

// ---------- the bag (Rucksack): things taken out for a project, unpacked all at once
let bagState = null;
const bagOn = () => !!(bagState && bagState.open);
async function refreshBag() {
  try { bagState = await api('GET', '/api/bag'); } catch (err) { bagState = null; }
  drawBagBar();
}
function drawBagBar() {
  const bar = $('bagbar');
  const on = bagOn() && !current.startsWith('/bag');
  bar.hidden = !on;
  document.body.classList.toggle('has-bagbar', on);
  if (!on) { bar.replaceChildren(); return; }
  const n = bagState.items.filter((x) => !(x.goes_with && x.attached && bagState.items.some((y) => y.id === x.goes_with))).length;
  bar.replaceChildren(h('a', { class: 'bagbar-in', href: '#/bag' },
    h('span', { class: 'bagbar-icon', 'aria-hidden': 'true', text: '◈' }),
    h('span', { class: 'bagbar-text' }, h('strong', { text: bagState.name || t('bag') }),
      h('span', { class: 'muted', text: ' · ' + n + ' ' + t('bagThings') + (bagState.project ? ' · ' + t('bagFor') + ' ' + bagState.project : '') })),
    h('span', { class: 'btn small', text: t('bagOpen') })));
}
// in the bag already (directly or inside something in it)?
function inBag(x) {
  if (!bagState || !bagState.id) return false;
  if (x.id === bagState.id || x.in_bag) return true;
  return (x.path || []).some((p) => p.id === bagState.id) || bagState.items.some((y) => y.id === x.id);
}
const canBag = (x) => (x.kind === 'item' || x.kind === 'box') && !x.bulk && !inBag(x);
function withBagBtn(x, row) {
  if (!bagOn() || !canBag(x)) return row;
  const btn = h('button', { class: 'small', text: '+ ' + t('bag'), 'aria-label': t('toBag') + ': ' + x.name });
  btn.onclick = async (ev) => {
    ev.preventDefault(); ev.stopPropagation();
    if (await addToBag(x, true)) { btn.textContent = '✓ ' + t('inBagShort'); btn.disabled = true; }
  };
  return h('div', { class: 'accrow' }, row, h('span', { class: 'accbtns' }, btn));
}
function askNumber(title, max, def) {
  return new Promise((resolve) => {
    const n = h('input', { type: 'number', min: '1', max: String(max), value: String(def), inputmode: 'numeric', 'aria-label': t('quantity') });
    let done = false;
    const go = () => { const v = parseInt(n.value || '0', 10); if (!(v >= 1 && v <= max)) { n.focus(); return; } done = true; closeDialog(); resolve(v); };
    n.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); go(); } });
    openDialog(title, h('div', { class: 'form' }, h('div', { class: 'field' }, h('label', { text: `${t('quantity')} (${max} ${t('avail')})` }), n),
      h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'primary small', text: t('toBag'), onclick: go }))));
    onDialogClosed(() => { if (!done) resolve(null); });
    setTimeout(() => n.select(), 50);
  });
}
// stay: true = keep the current view (search results), only refresh the bar
async function addToBag(x, stay) {
  const counted = x.quantity !== null && x.quantity !== undefined;
  const busy = x.uses ? (x.uses.length || (x.loans || []).length) : (x.in_use || x.lent);
  let qty = null;
  if (counted) {
    const free = x.uses ? freeUnits(x) : x.quantity - (x.used || 0) - (x.lent || 0);
    if (free < 1) { if (!confirm(x.name + ' ' + t('busyBagQ'))) return false; } else {
      qty = await askNumber(t('howManyBag') + ' – ' + x.name, free, free);
      if (qty === null) return false;
    }
  } else if (busy && !confirm(x.name + ' ' + t('busyBagQ'))) return false;
  try {
    const r = await api('POST', '/api/bag/add', { id: x.id, quantity: qty });
    toast(t('addedToBag') + ': ' + r.entry.name + (qty ? ' (' + qty + ')' : ''));
    if (stay) await refreshBag(); else route();
    return true;
  } catch (err) { fail(err); return false; }
}
async function bagStartDialog(ev) {
  if (ev) ev.preventDefault();
  const pick = await projectPicker(bagState && bagState.project_id);
  const go = async () => {
    try { await api('POST', '/api/bag/start', pick.value()); closeDialog(); location.hash = '#/bag'; route(); } catch (err) { fail(err); }
  };
  openDialog(t('bagStartT'), h('div', { class: 'form' }, h('p', { class: 'muted', text: t('bagStartHint') }),
    h('div', { class: 'field' }, h('label', { text: t('project') + ' (' + t('optional') + ')' }), pick.el),
    h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'primary small', text: bagOn() ? t('save') : t('startPacking'), onclick: go }))));
}
function bagResultToast(r, verb) {
  const parts = [];
  if (r.done.length) parts.push(verb + ': ' + r.done.join(', ') + (r.to ? ' → ' + r.to : ''));
  if (r.used && r.used.length) parts.push(t('inUse') + ' · ' + r.project);
  if (r.closed) parts.push(t('bagClosed'));
  if (r.skipped && r.skipped.length) toast(t('notDone') + ': ' + r.skipped.join('; '), true);
  if (parts.length) toast(parts.join(' · '));
}
async function bagReturn(ids) {
  try { bagResultToast(await api('POST', '/api/bag/return', { ids }), t('putBackDone')); route(); } catch (err) { fail(err); }
}
async function unpackDialog(ids) {
  const pick = await projectPicker(bagState.project_id);
  let to = null;
  const where = h('span', { class: 'spacer', text: t('noPlaceYet') });
  const setTo = (x) => { to = x; where.textContent = x ? pathText((x.path || []).concat([{ name: x.name }])) : t('noPlaceYet'); };
  const choose = async () => {
    const x = await pickLocation(t('unpackTo'), { kindOK: (l) => l.kind === 'place' || l.kind === 'box' || (l.kind === 'site' && l.direct) });
    reopen(); if (x) setTo(x);
  };
  // a new place: first the site, then its name right here in the dialog
  let newSite = null;
  const newName = h('input', { placeholder: t('newPlaceName'), maxlength: '120', autocomplete: 'off', 'aria-label': t('newPlaceName') });
  newName.classList.add('spacer');
  const newIn = h('span', { class: 'muted' });
  const create = async () => {
    const n = newName.value.trim();
    if (!n) { newName.focus(); return; }
    try {
      const x = await api('POST', '/api/entries', { kind: 'place', name: n, parent_id: newSite.id });
      setTo(Object.assign(x, { path: (newSite.path || []).concat([{ name: newSite.name }]) }));
      newRow.hidden = true; newName.value = '';
    } catch (err) { fail(err); }
  };
  newName.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); create(); } });
  const newRow = h('div', { class: 'field' }, newIn, h('div', { class: 'row' }, newName, h('button', { class: 'small', text: t('add'), onclick: create })));
  newRow.hidden = true;
  const newPlace = async () => {
    const site = await pickLocation(t('pickSite'), { kindOK: (l) => l.kind === 'site' });
    reopen();
    if (!site) return;
    newSite = site;
    newIn.textContent = t('newPlaceIn') + ' ' + site.name + ':';
    newRow.hidden = false;
    setTimeout(() => newName.focus(), 50);
  };
  const go = async () => {
    if (!to) { choose(); return; }
    const v = pick.value();
    const body = Object.assign({ to: to.id, ids }, Object.keys(v).length ? v : { no_project: true });
    try { const r = await api('POST', '/api/bag/unpack', body); closeDialog(); bagResultToast(r, t('unpacked')); route(); } catch (err) { fail(err); }
  };
  const body = h('div', { class: 'form' },
    h('div', { class: 'field' }, h('label', { text: t('unpackTo') }), h('div', { class: 'parentbox' }, where,
      h('button', { class: 'small', text: t('pickPlaceBtn'), onclick: choose }), h('button', { class: 'small ghost', text: t('newPlaceBtn'), onclick: newPlace }))),
    newRow,
    h('div', { class: 'field' }, h('label', { text: t('project') }), pick.el, h('p', { class: 'muted', text: t('unpackProjectHint') })),
    h('div', { class: 'row field' }, h('span', { class: 'spacer' }), h('button', { class: 'primary small', text: t('unpackGo'), onclick: go })));
  const title = t('unpackT') + (ids && ids.length ? ' (' + ids.length + ')' : '');
  // the place picker uses the same dialog: put this one back afterwards, keeping what was chosen
  const reopen = () => { openDialog(title, body); };
  reopen();
}
async function bagView() {
  document.title = t('bag') + ' – ' + document.body.dataset.title;
  const b = bagState || { items: [], open: false };
  const items = b.items;
  const ids = new Set(items.map((x) => x.id));
  const nested = (x) => x.goes_with && x.attached && ids.has(x.goes_with);
  const under = {};
  for (const x of items) if (nested(x)) (under[x.goes_with] = under[x.goes_with] || []).push(x);
  const checks = [];
  const list = h('div', { class: 'list' });
  const addRow = (x, depth) => {
    const row = entryRow(Object.assign({}, x, { path: [] }), depth ? { accessory: true } : undefined);
    const from = x.from && x.from.length ? t('cameFrom') + ' ' + pathText(x.from) : depth ? t('goesAlong') : t('unknownFrom');
    const sub = row.querySelector('.sub');
    if (sub) sub.textContent = from + ' · ' + sub.textContent; else row.querySelector('.main').append(h('span', { class: 'sub', text: from }));
    if (depth) { row.style.paddingLeft = (18 + 22 * depth) + 'px'; list.append(row); } else {
      const cb = h('input', { type: 'checkbox', 'aria-label': x.name });
      cb.dataset.id = String(x.id);
      checks.push(cb);
      list.append(h('div', { class: 'accrow' }, h('label', { class: 'bagcheck' }, cb), row, h('span', { class: 'accbtns' },
        x.from && x.from.length ? h('button', { class: 'small ghost', text: t('putBackOne'), onclick: () => bagReturn([x.id]) }) : null)));
    }
    for (const a of under[x.id] || []) addRow(a, depth + 1);
  };
  for (const x of items) if (!nested(x)) addRow(x, 0);
  if (!items.length) list.append(h('div', { class: 'empty-li', text: t('bagEmpty') }));
  const selected = () => checks.filter((c) => c.checked).map((c) => +c.dataset.id);
  const unpackBtn = h('button', { class: 'primary', text: t('unpackAll'), onclick: () => unpackDialog(selected()) });
  const sync = () => { unpackBtn.textContent = selected().length ? t('unpackSel') : t('unpackAll'); };
  checks.forEach((c) => c.addEventListener('change', sync));
  const head = h('div', { class: 'panel-head' }, h('h3', { text: b.name || t('bag') }), h('span', { class: 'meta', text: String(checks.length) }),
    b.project ? h('a', { class: 'tag', href: '#/p/' + b.project_id, text: t('bagFor') + ' ' + b.project }) : null,
    h('span', { class: 'spacer' }), b.open ? h('button', { class: 'small ghost', text: t('changeProject'), onclick: bagStartDialog }) : null);
  const foot = h('div', { class: 'panel-foot' }, h('span', { class: 'spacer' }));
  if (items.length) {
    foot.append(h('button', { class: 'ghost', text: t('returnAll'), onclick: () => { if (confirm(t('returnAllQ'))) bagReturn([]); } }), unpackBtn);
  } else if (b.open) {
    foot.append(h('button', { class: 'ghost', text: t('endPacking'), onclick: async () => { try { await api('POST', '/api/bag/close'); location.hash = '#/'; } catch (err) { fail(err); } } }));
  } else {
    foot.append(h('button', { class: 'primary', text: t('packBag'), onclick: bagStartDialog }));
  }
  render(panel(head, b.open || items.length ? null : h('p', { class: 'panel-body muted', text: t('bagStartHint') }), list, foot));
}

function start() {
  $('nav-settings').textContent = t('settings');
  $('nav-connect').textContent = t('connect');
  $('dlg-close').textContent = t('close');
  $('dlg-close').addEventListener('click', closeDialog);
  onDialogClosed(() => document.documentElement.classList.remove('dialog-open'), true); // the page behind is free again
  if (window.visualViewport) {
    window.visualViewport.addEventListener('resize', syncViewport);
    window.visualViewport.addEventListener('scroll', syncViewport);
  }
  syncViewport();
  document.documentElement.lang = DE ? 'de' : 'en';
  updateNav();
  setupSearch();
  window.addEventListener('hashchange', onHashChange);
  // opening a search result: the results get their own history entry first, so back returns to them
  $('searchview').addEventListener('click', (ev) => {
    const a = ev.target.closest('a[href^="#/"]');
    const q = $('q').value.trim();
    if (!a || !q || ev.metaKey || ev.ctrlKey || ev.shiftKey) return;
    ev.preventDefault();
    const to = a.getAttribute('href');
    history.pushState(null, '', '#/s/' + encodeURIComponent(q));
    location.hash = to;
  });
  route();
}
start();

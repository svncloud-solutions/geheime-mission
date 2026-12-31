// Client für „Geheime Mission“. Namen und Missionen sind fremde Eingaben und
// gelangen nur über textContent in die Seite.
const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => [...root.querySelectorAll(s)];
const KINDS = { satz: 'Satz', reaktion: 'Reaktion', aufgabe: 'Aufgabe' };
const sleep = ms => new Promise(done => setTimeout(done, ms));

// iOS verkleinert bei offener Tastatur nur den sichtbaren Ausschnitt. Feste und
// klebende Knöpfe rücken deshalb um diese Höhe nach oben.
const vv = window.visualViewport;
if (vv) {
  const update = () => {
    const h = vv.scale > 1.01 ? 0 : Math.max(0, Math.round(innerHeight - vv.height - vv.offsetTop));
    document.documentElement.style.setProperty('--kb', `${h > 60 ? h : 0}px`);
  };
  vv.addEventListener('resize', update);
  vv.addEventListener('scroll', update);
}

({ new: newPage, game: gamePage, card: cardPage })[document.body.dataset.page]?.();

function newPage() {
  const names = $('#names');
  const max = Number(names.dataset.max);
  const rows = () => $$('.name-row', names);
  const sync = () => {
    $('#add').hidden = rows().length >= max;
    for (const r of rows()) $('.remove', r).hidden = rows().length <= 2;
  };
  const add = () => {
    if (rows().length >= max) return;
    const row = rows()[0].cloneNode(true);
    $('input', row).value = '';
    names.append(row);
    sync();
    $('input', row).focus();
  };
  $('#add').onclick = add;
  $('#title').onkeydown = e => {
    if (e.key !== 'Enter' || e.isComposing) return;
    e.preventDefault(); // Enter soll das Spiel nicht gleich erstellen
    e.target.blur();
  };
  names.onclick = e => {
    const b = e.target.closest('.remove');
    if (!b) return;
    b.closest('.name-row').remove();
    sync();
  };
  names.onkeydown = e => {
    if (e.key !== 'Enter' || e.target.tagName !== 'INPUT') return;
    e.preventDefault();
    const all = $$('input', names);
    const next = all[all.indexOf(e.target) + 1];
    if (next) next.focus();
    else if (e.target.value.trim() && all.length < max) add();
    else e.target.blur();
  };
  $('#new').onsubmit = () => {
    $('#create').disabled = true;
    $('#create').textContent = 'Wird erstellt …';
  };
  // Nach „Zurück“ steht die Seite so da, wie sie verlassen wurde.
  addEventListener('pageshow', () => {
    $('#create').disabled = false;
    $('#create').textContent = 'Spiel erstellen';
  });
  sync();

  for (const t of $$('[name=thema]')) {
    t.onchange = () => {
      document.body.dataset.theme = document.documentElement.dataset.theme = t.value;
      $('meta[name=theme-color]').content = t.dataset.color;
    };
    if (t.checked) t.onchange(); // Browser stellen beim Neuladen eine frühere Wahl wieder her
  }
}

function cardPage() {
  $('#do-print').onclick = () => window.print();

  // Groß anzeigen: füllt den Bildschirm und hält ihn wach. Der Zustand steht in der Adresse,
  // damit „Zurück“ die Anzeige schließt und sich die Ansicht direkt öffnen lässt.
  const on = () => location.hash === '#anzeigen';
  const awake = async () => {
    try {
      if (on() && !document.hidden) await navigator.wakeLock.request('screen');
    } catch { /* älteres Gerät oder Stromsparmodus: dann gilt die Bildschirmsperre des Geräts */ }
  };
  const update = () => {
    document.body.toggleAttribute('data-show', on());
    if (on()) return awake();
    if (document.fullscreenElement) document.exitFullscreen();
  };
  const end = () => {
    if (!on()) return;
    history.replaceState(null, '', location.pathname);
    update();
  };
  $('#show').onclick = () => {
    document.documentElement.requestFullscreen?.().catch(() => {}); // iPhones kennen das nicht
    location.hash = 'anzeigen';
  };
  $('#show-end').onclick = end;
  addEventListener('hashchange', update);
  addEventListener('keydown', e => { if (e.key === 'Escape') end(); });
  document.addEventListener('visibilitychange', awake);
  update();
}

function gamePage() {
  const { dataset } = document.body;
  const api = `/api/g/${dataset.game}`;
  let state = JSON.parse(dataset.state);
  let etag = dataset.etag;
  let version = 0; // zählt übernommene Stände, damit alte Antworten nichts zurückdrehen
  let card = null; // eigene Missionen, nur im Speicher
  let skew = 0; // Serveruhr minus eigene Uhr
  let connected = true;
  let busy = false;
  let pollTimer = 0;
  let toastTimer = 0;
  let cardTimer = 0;
  let sheet = null;
  let returnTo = null;
  const byId = id => state.players.find(p => p.id === id);
  // Wer das Spiel gerade erstellt hat, sieht zuerst Link und Spielkarte.
  if (location.hash === '#neu') {
    dataset.fresh = '';
    $('#invite-title').textContent = 'Dein Spiel ist fertig.';
    history.replaceState(null, '', location.pathname);
  }

  // --- Verbindung ---

  const setConnected = ok => {
    connected = ok;
    $('#offline').hidden = ok;
  };

  async function call(path, data, tries = 4) {
    for (let n = 1; ; n++) {
      try {
        const res = await fetch(api + path, {
          method: data ? 'POST' : 'GET',
          headers: data ? { 'Content-Type': 'application/json' } : path ? {} : { 'If-None-Match': etag },
          body: data && JSON.stringify(data),
          cache: 'no-store',
          signal: AbortSignal.timeout(10000),
        });
        // So antwortet ein Proxy, während der Server neu startet.
        if ([502, 503, 504].includes(res.status)) throw new Error('Server nicht erreichbar');
        setConnected(true);
        const date = Date.parse(res.headers.get('Date'));
        if (date) skew = date - Date.now();
        if (res.status === 304) return null;
        const json = await res.json();
        if (res.status === 404) location.reload();
        if (!res.ok) throw Object.assign(new Error(json.message), { rule: json.error });
        if (json.phase) json.etag = res.headers.get('ETag');
        return json;
      } catch (err) {
        if (err.rule) throw err;
        setConnected(false);
        if (n >= tries) throw err;
        await sleep(n * 1000);
      }
    }
  }

  const refused = err => (err.rule ? err.message : 'Keine Verbindung. Versuch es gleich nochmal.');

  // Führt eine Änderung aus und verhindert doppeltes Tippen.
  async function act(path, data, tries) {
    if (busy) return null;
    busy = true;
    try {
      const next = await call(path, data, tries);
      if (next.phase) apply(next);
      return next;
    } catch (err) {
      toast(refused(err));
      if (err.rule) refresh();
      return null;
    } finally {
      busy = false;
    }
  }

  async function refresh() {
    const seen = version;
    try {
      const next = await call('', null, 1);
      if (next && seen === version) apply(next);
    } catch { /* die Meldung steht schon da */ }
    schedule();
  }

  // Lobby und Auflösung fragen alle 3 Sekunden nach. Im laufenden Spiel wartet
  // nur ein einzelner Abruf auf die Uhrzeit der Auflösung.
  function schedule() {
    clearTimeout(pollTimer);
    if (document.hidden) return;
    let wait = 3000;
    if (connected && state.phase === 'running') {
      wait = Math.max(1000, Date.parse(state.revealAt) - Date.now() - skew + 300);
    }
    pollTimer = setTimeout(refresh, wait);
  }

  // --- Anzeige ---

  function apply(next) {
    const before = state;
    state = next;
    etag = next.etag; // erst hier: eine verworfene Antwort darf das ETag nicht ändern
    version++;
    if (next.me !== before.me || next.phase !== before.phase) card = null;
    if (next.me === null && before.me !== null && sheet) close();
    if (before.phase === 'lobby' && next.phase !== 'lobby' && next.me !== null) draw();
    render();
    schedule();
  }

  function draw() {
    const g = $('#stage');
    if (sheet) close();
    g.classList.add('draw');
    g.scrollIntoView({ block: 'center' });
    setTimeout(() => {
      g.classList.remove('draw');
      render();
    }, matchMedia('(prefers-reduced-motion:reduce)').matches ? 200 : 1600);
  }

  const set = (el, text) => { if (el.textContent !== text) el.textContent = text; };

  function lead() {
    if (state.me === null) {
      if (state.phase === 'lobby') return dataset.fresh === undefined ? 'Du bist eingeladen. Wer bist du?' : 'Teile den Link oder zeig die Spielkarte. Dann trag dich selbst ein.';
      return 'Das Spiel läuft schon. Tipp auf deinen Namen.';
    }
    const me = byId(state.me).name;
    if (state.phase === 'lobby') return `Hallo ${me}! Sobald alle da sind, geht’s los.`;
    if (state.phase === 'running') return `Hallo ${me}! Merk dir deine zwei Missionen und leg das Handy weg.`;
    return `Es ist so weit, ${me}! Holt alle zusammen.`;
  }

  function label(p) {
    if (state.phase === 'lobby' || state.me === null) return p.id === state.me ? 'das bist du' : p.claimed ? 'vergeben' : 'frei';
    return p.id === state.me ? 'antippen' : p.claimed ? 'geheim' : 'fehlt noch';
  }

  // Gleicht eine Liste von Elementen mit den Personen ab. Bestehende Elemente
  // bleiben stehen, damit Fokus und Animationen erhalten bleiben.
  function sync(root, create, update) {
    for (const el of [...root.children]) if (!byId(Number(el.dataset.player))) el.remove();
    state.players.forEach((p, i) => {
      let el = $(`:scope > [data-player="${p.id}"]`, root);
      if (!el) {
        el = create();
        el.dataset.player = p.id;
      }
      if (root.children[i] !== el) root.insertBefore(el, root.children[i] || null);
      update(el, p);
    });
  }
  const fromTemplate = id => () => $(id).content.firstElementChild.cloneNode(true);

  const nameSize = name => {
    const n = [...name].length;
    return n <= 7 ? 's' : n <= 12 ? 'm' : 'l';
  };

  function render() {
    const inGame = state.me !== null;
    const drawing = $('#stage').classList.contains('draw');
    dataset.phase = state.phase;
    dataset.me = inGame ? state.me : '';
    set($('#lead'), drawing ? 'Wird verlost …' : lead());
    for (const el of $$('[data-when]')) set(el, state.when);
    for (const el of $$('[data-day]')) set(el, state.day);

    sync($('#players'), fromTemplate('#t-player'), (el, p) => {
      el.dataset.size = nameSize(p.name);
      el.classList.toggle('on', p.claimed);
      el.classList.toggle('dealt', p.id === state.me && state.phase !== 'lobby' && !drawing);
      set($('b', el), p.name);
      set($('small', el), label(p));
    });
    $('#empty').hidden = state.players.length > 0;

    $('#join').hidden = !state.canJoin;
    set($('#join-label'), state.players.length ? 'Du stehst nicht dabei? Trag dich ein.' : 'Wie heißt du?');

    $('#alerts').hidden = !state.alerts;
    if (state.alerts) set($('#alerts'), `${state.alerts} ${state.alerts === 1 ? 'Fehlversuch' : 'Fehlversuche'} mit deinem Namen`);

    const claimed = state.players.filter(p => p.claimed).length;
    $('#start').disabled = claimed < 2;
    set($('#start-hint'), claimed < 2 ? 'Ihr müsst mindestens zu zweit sein.' : claimed === state.players.length ? `${claimed} sind da.` : `${claimed} von ${state.players.length} sind da.`);
    renderEnd();
  }

  function renderEnd() {
    if (state.phase !== 'reveal') return;
    sync($('#places'), fromTemplate('#t-place'), (el, p) => {
      set($('h3', el), p.name);
      $('[data-flip]', el).hidden = p.revealed;
      $('ul', el).hidden = !p.revealed;
      if (!p.revealed) return;
      $$('li', el).forEach((li, m) => {
        const x = p.missions[m];
        set($('i', li), KINDS[x.kind]);
        set($('b', li), x.title);
        set($('span', li), x.hint);
        const chip = $('button', li);
        chip.setAttribute('aria-pressed', x.busted);
        set(chip, x.busted ? 'Aufgeflogen' : 'Unentdeckt');
      });
    });
    $('#awards').hidden = !state.open;
    for (const el of $$('[data-award]')) {
      sync($('.picks', el), () => {
        const b = document.createElement('button');
        b.className = 'alt chip';
        return b;
      }, (b, p) => {
        set(b, p.name);
        b.setAttribute('aria-pressed', state.winners[el.dataset.award] === p.id);
      });
    }
  }

  function toast(text) {
    const t = $('#toast');
    t.textContent = text;
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { t.hidden = true; }, 4000);
  }

  // --- Vollbildkarten ---

  function open(id, focus) {
    if (sheet) sheet.hidden = true;
    else returnTo = document.activeElement;
    sheet = $(`#s-${id}`);
    sheet.hidden = false;
    sheet.scrollTop = 0;
    $('#page').inert = true;
    document.documentElement.style.overflow = 'hidden';
    (focus || sheet).focus({ preventScroll: true });
  }

  function close() {
    if (!sheet) return;
    if (sheet.id === 's-card') hideCard();
    sheet.hidden = true;
    sheet = null;
    $('#page').inert = false;
    document.documentElement.style.overflow = '';
    returnTo?.focus({ preventScroll: true });
  }

  function ask(title, text, yes, action) {
    $('#confirm-title').textContent = title;
    $('#confirm-text').textContent = text;
    $('#confirm-yes').textContent = yes;
    $('#confirm-yes').onclick = action;
    open('confirm');
  }

  async function loadCard() {
    if (card) return card;
    try {
      card = await call('/me');
    } catch (err) {
      toast(refused(err));
      if (err.rule) refresh();
    }
    return card;
  }

  async function showCard() {
    const c = await loadCard();
    if (!c?.missions || document.hidden) return;
    $('#card-name').textContent = c.name;
    $('#card-number').textContent = c.number;
    $$('#s-card .mission').forEach((el, m) => {
      $('i', el).textContent = `${c.missions[m].kind === 'satz' ? 'Dein' : 'Deine'} ${KINDS[c.missions[m].kind]}`;
      $('h3', el).textContent = c.missions[m].title;
      $('p', el).textContent = c.missions[m].hint;
    });
    open('card');
    clearTimeout(cardTimer);
    cardTimer = setTimeout(close, 60000);
  }

  function hideCard() {
    clearTimeout(cardTimer);
    for (const el of $$('#s-card .mission h3, #s-card .mission p, #card-number')) el.textContent = '';
  }

  async function showNumber() {
    const c = await loadCard();
    if (!c) return;
    $('#number-value').textContent = c.number;
    open('number');
  }

  // --- Aktionen ---

  // Geht die Antwort verloren, erkennt der Server die Wiederholung am Schlüssel.
  const newKey = () => [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, '0')).join('');

  function welcome(number) {
    $('#number-value').textContent = number;
    open('number');
    refresh();
  }

  function claim(p) {
    const key = newKey();
    ask(`Du bist ${p.name}?`, `Danach gehört dieses Handy zu ${p.name}. Du bekommst eine Sicherheitszahl.`, 'Ja, das bin ich', async () => {
      const res = await act('/claim', { player: p.id, key });
      if (res) welcome(res.number);
      else close();
    });
  }

  let joinKey = newKey();
  $('#join').onsubmit = async e => {
    e.preventDefault();
    const field = $('#join-name');
    const name = field.value.trim().replace(/\s+/g, ' ');
    $('#join-err').textContent = '';
    if (!name) {
      $('#join-err').textContent = 'Schreib zuerst deinen Namen hin.';
      return field.focus();
    }
    const known = state.players.find(p => p.name.toLowerCase() === name.toLowerCase());
    if (known) return known.claimed ? login(known) : claim(known);
    if (busy) return;
    busy = true;
    try {
      const res = await call('/join', { name, key: joinKey });
      joinKey = newKey();
      field.value = '';
      field.blur();
      welcome(res.number);
    } catch (err) {
      $('#join-err').textContent = refused(err);
      if (err.rule) refresh();
    } finally {
      busy = false;
    }
  };

  function login(p) {
    $('#login-title').textContent = `Du bist ${p.name}?`;
    $('#login-number').value = '';
    $('#login-err').textContent = '';
    $('#login').onsubmit = async e => {
      e.preventDefault();
      const field = $('#login-number');
      const number = field.value.trim();
      if (!/^\d\d$/.test(number)) {
        $('#login-err').textContent = 'Die Sicherheitszahl hat zwei Ziffern.';
        return field.focus();
      }
      if (busy) return;
      busy = true;
      try {
        // Ohne Wiederholung, sonst könnte ein Funkloch als zweiter Fehlversuch zählen.
        const next = await call('/login', { player: p.id, number }, 1);
        close();
        apply(next);
      } catch (err) {
        $('#login-err').textContent = refused(err);
        field.select();
      } finally {
        busy = false;
      }
    };
    open('login', $('#login-number'));
  }

  $('#players').onclick = e => {
    const b = e.target.closest('.player');
    if (!b || $('#stage').classList.contains('draw')) return;
    const p = byId(Number(b.dataset.player));
    if (!p) return;
    if (state.me === null) return p.claimed ? login(p) : claim(p);
    if (p.id !== state.me) return toast(`Finger weg, das gehört ${p.name}.`);
    return state.phase === 'lobby' ? showNumber() : showCard();
  };

  $('#number').onclick = showNumber;
  $('#release').onclick = () => ask('Das bist du nicht?', 'Der Name wird wieder frei, und die Sicherheitszahl gilt nicht mehr.', 'Namen freigeben', async () => {
    await act('/release', {});
    close();
  });
  $('#start').onclick = () => {
    const missing = state.players.filter(p => !p.claimed).map(p => p.name);
    $('#start-title').textContent = missing.length ? 'Trotzdem starten?' : 'Kann’s losgehen?';
    $('#start-text').textContent = missing.length
      ? `Es ${missing.length === 1 ? 'fehlt' : 'fehlen'} noch: ${missing.join(', ')}. Ihre Missionen werden mit ausgelost, den Namen wählen sie später.`
      : 'Alle auf der Liste sind da. Nach dem Start kann niemand mehr dazukommen.';
    $('#start-at').value = state.startAt;
    $('#start-err').textContent = '';
    open('start');
  };
  $('#start-form').onsubmit = async e => {
    e.preventDefault();
    const revealAt = $('#start-at').value;
    if (!revealAt) {
      $('#start-err').textContent = 'Gib Tag und Uhrzeit der Auflösung an.';
      return;
    }
    if (busy) return;
    busy = true;
    try {
      apply(await call('/start', { revealAt }));
    } catch (err) {
      $('#start-err').textContent = refused(err);
      if (err.rule) refresh();
    } finally {
      busy = false;
    }
  };
  for (const b of $$('[data-open=card]')) b.onclick = showCard;
  $('#end').onclick = () => open('end');

  $('#s-end').onclick = e => {
    const b = e.target.closest('button');
    if (!b) return;
    const player = Number(b.closest('[data-player]')?.dataset.player);
    const award = b.closest('[data-award]');
    const on = b.getAttribute('aria-pressed') === 'true';
    if ('flip' in b.dataset) act('/reveal', { player });
    else if ('mission' in b.dataset) act('/busted', { player, mission: Number(b.dataset.mission), busted: !on });
    else if (award) act('/award', { award: Number(award.dataset.award), player: on ? null : player });
  };

  // --- Einladen ---

  const link = $('#link').value;
  if (navigator.share) {
    $('#share').hidden = false;
    $('#share').onclick = async () => {
      try {
        await navigator.share({ title: 'Geheime Mission', text: 'Du bist zu Geheime Mission eingeladen.', url: link });
      } catch (err) {
        if (err.name !== 'AbortError') copy();
      }
    };
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(link);
      toast('Link kopiert.');
    } catch {
      // Eingebaute Browser mancher Messenger sperren die Zwischenablage.
      $('#link').hidden = false;
      $('#link').focus();
      $('#link').setSelectionRange(0, link.length);
      const ok = document.execCommand?.('copy');
      toast(ok ? 'Link kopiert.' : 'Halte den Link gedrückt, um ihn zu kopieren.');
    }
  }
  $('#copy').onclick = copy;
  $('#qr')?.addEventListener('click', () => open('qr'));

  // --- Lebenszyklus ---

  for (const b of $$('[data-close]')) b.addEventListener('click', close);
  addEventListener('keydown', e => { if (e.key === 'Escape') close(); });
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) return refresh();
    clearTimeout(pollTimer);
    if (sheet?.id === 's-card') close();
  });
  addEventListener('pagehide', () => { if (sheet?.id === 's-card') close(); });
  addEventListener('pageshow', e => { if (e.persisted) refresh(); });
  addEventListener('online', refresh);

  render();
  schedule();
}

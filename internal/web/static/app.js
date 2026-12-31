// Client für „Geheime Mission“. Namen und Missionen sind fremde Eingaben und
// gelangen nur über textContent in die Seite.
const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => [...root.querySelectorAll(s)];
const KINDS = { satz: 'Dein Satz', reaktion: 'Deine Reaktion', aufgabe: 'Deine Aufgabe' };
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

({ new: newPage, game: gamePage })[document.body.dataset.page]?.();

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
        if (json.phase) etag = res.headers.get('ETag');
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
    version++;
    if (next.me !== before.me || next.phase !== before.phase) card = null;
    if (next.me === null && before.me !== null && sheet) close();
    if (before.phase === 'lobby' && next.phase !== 'lobby' && next.me !== null) draw();
    render();
    schedule();
  }

  function draw() {
    const g = $('#grill');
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
    const me = state.me !== null && state.players[state.me].name;
    if (!me) return state.tooLate ? 'Die Uhrzeit der Auflösung ist vorbei. Erstellt ein neues Spiel.' : 'Wer bist du? Tipp auf deinen Namen.';
    if (state.phase === 'lobby') return state.tooLate ? 'Die Uhrzeit der Auflösung ist vorbei. Erstellt ein neues Spiel.' : `Hallo ${me}! Sobald alle da sind, geht’s los.`;
    if (state.phase === 'running') return `Hallo ${me}! Merk dir deine zwei Missionen und leg das Handy weg.`;
    return `Es ist so weit, ${me}! Holt alle an den Tisch.`;
  }

  function label(p, i) {
    if (state.phase === 'lobby' || state.me === null) return i === state.me ? 'das bist du' : p.claimed ? 'vergeben' : 'frei';
    return i === state.me ? 'antippen' : p.claimed ? 'geheim' : 'fehlt noch';
  }

  function render() {
    const inGame = state.me !== null;
    const drawing = $('#grill').classList.contains('draw');
    dataset.phase = state.phase;
    dataset.me = inGame ? state.me : '';
    set($('#lead'), drawing ? 'Wird verlost …' : lead());

    for (const b of $$('.pan')) {
      const i = Number(b.dataset.player);
      const p = state.players[i];
      b.classList.toggle('on', p.claimed);
      b.classList.toggle('dealt', inGame && i === state.me && state.phase !== 'lobby' && !drawing);
      set($('small', b), label(p, i));
    }

    $('#alerts').hidden = !state.alerts;
    if (state.alerts) set($('#alerts'), `${state.alerts} ${state.alerts === 1 ? 'Fehlversuch' : 'Fehlversuche'} mit deinem Namen`);

    const claimed = state.players.filter(p => p.claimed).length;
    $('#start').disabled = claimed < 2 || state.tooLate;
    set($('#start-hint'), claimed < 2 ? 'Es müssen mindestens zwei Namen vergeben sein.' : `${claimed} von ${state.players.length} sind da.`);
    renderEnd();
  }

  function renderEnd() {
    for (const el of $$('[data-place]')) {
      const p = state.players[el.dataset.place];
      const list = $('ul', el);
      $('[data-flip]', el).hidden = p.revealed;
      list.hidden = !p.revealed;
      if (!p.revealed) continue;
      $$('li', list).forEach((li, m) => {
        const x = p.missions[m];
        set($('b', li), x.title);
        set($('span', li), x.hint);
        const chip = $('button', li);
        chip.setAttribute('aria-pressed', x.busted);
        set(chip, x.busted ? 'Aufgeflogen' : 'Unentdeckt');
      });
    }
    $('#awards').hidden = !state.open;
    for (const el of $$('[data-award]')) {
      for (const b of $$('[data-winner]', el)) {
        b.setAttribute('aria-pressed', state.winners[el.dataset.award] === Number(b.dataset.winner));
      }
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

  function ask(title, text, yes, action, no = 'Zurück') {
    $('#confirm-title').textContent = title;
    $('#confirm-text').textContent = text;
    $('#confirm-yes').textContent = yes;
    $('#confirm-no').textContent = no;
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
      $('i', el).textContent = KINDS[c.missions[m].kind];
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

  function claim(i) {
    const { name } = state.players[i];
    // Geht die Antwort verloren, erkennt der Server die Wiederholung am Schlüssel.
    const key = [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, '0')).join('');
    ask(`Du bist ${name}?`, `Danach gehört dieses Handy zu ${name}. Du bekommst eine Sicherheitszahl.`, 'Ja, das bin ich', async () => {
      const res = await act('/claim', { player: i, key });
      if (!res) return close();
      $('#number-value').textContent = res.number;
      open('number');
      refresh();
    });
  }

  function login(i) {
    $('#login-title').textContent = `Du bist ${state.players[i].name}?`;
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
        const next = await call('/login', { player: i, number }, 1);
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

  $('.pans').onclick = e => {
    const b = e.target.closest('.pan');
    if (!b || $('#grill').classList.contains('draw')) return;
    const i = Number(b.dataset.player);
    const p = state.players[i];
    if (state.me === null) return p.claimed ? login(i) : claim(i);
    if (i !== state.me) return toast(`Finger weg, das gehört ${p.name}.`);
    return state.phase === 'lobby' ? showNumber() : showCard();
  };

  $('#number').onclick = showNumber;
  $('#release').onclick = () => ask('Das bist du nicht?', 'Der Name wird wieder frei, und die Sicherheitszahl gilt nicht mehr.', 'Namen freigeben', async () => {
    await act('/release', {});
    close();
  });
  $('#start').onclick = () => {
    const missing = state.players.filter(p => !p.claimed).map(p => p.name);
    const text = missing.length
      ? `Es ${missing.length === 1 ? 'fehlt' : 'fehlen'} noch: ${missing.join(', ')}. Ihre Missionen werden mit ausgelost, den Namen wählen sie später.`
      : 'Alle sind da. Danach stehen die Missionen fest.';
    ask(missing.length ? 'Trotzdem starten?' : 'Kann’s losgehen?', text, 'Spiel starten', async () => {
      if (!await act('/start', {})) close();
    }, 'Noch warten');
  };
  for (const b of $$('[data-open=card]')) b.onclick = showCard;
  $('#end').onclick = () => open('end');

  $('#s-end').onclick = e => {
    const b = e.target.closest('button');
    const player = Number(b?.closest('[data-place]')?.dataset.place);
    if (!b) return;
    if ('flip' in b.dataset) act('/reveal', { player });
    if ('mission' in b.dataset) act('/busted', { player, mission: Number(b.dataset.mission), busted: b.getAttribute('aria-pressed') !== 'true' });
    if ('winner' in b.dataset) {
      const on = b.getAttribute('aria-pressed') === 'true';
      act('/award', { award: Number(b.closest('[data-award]').dataset.award), player: on ? null : Number(b.dataset.winner) });
    }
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

const { test, expect, createGame, claim, join, player, start } = require('./server');

test('vier Handys spielen eine Runde komplett durch', async ({ server, phone }) => {
  const names = ['Anna', '<b>Ben</b>', 'Zoë 👩‍🚀', 'Dana'];
  const phones = await Promise.all(names.map(() => phone()));
  const url = await createGame(server, phones[0], { names, theme: 'silvester' });
  await Promise.all(phones.slice(1).map(p => p.goto(url)));
  await Promise.all(phones.map((p, i) => claim(p, names[i])));

  // Die Lobby gleicht sich von selbst ab.
  for (const p of phones) await expect(p.locator('.player.on')).toHaveCount(4);
  await start(phones[2]);
  for (const p of phones) await expect(p.locator('body')).toHaveAttribute('data-phase', 'running');

  await expect(phones[0].locator('#invite')).toBeHidden();
  await expect(phones[0].locator('#act .fine')).toBeHidden();

  const missions = [];
  for (const p of phones) {
    await expect(p.locator('#s-card')).toBeHidden();
    await expect(p.locator('#s-card h3').first()).toHaveText('');
    await p.locator('[data-open=card]:visible').tap();
    const titles = p.locator('#s-card h3');
    await expect(titles.first()).toContainText('Testmission Satz');
    await expect(titles.nth(1)).toContainText(/Testmission (Reaktion|Aufgabe)/);
    missions.push(await titles.allTextContents());
    await p.locator('#s-card .go').tap();
    await expect(titles.first()).toHaveText('');
  }
  expect(new Set(missions.flat()).size).toBe(8);

  await expect(phones[0].locator('#stage')).not.toHaveClass(/draw/); // während der Verlosung gesperrt
  await player(phones[0], 'Dana').tap();
  await expect(phones[0].locator('#toast')).toHaveText('Finger weg, das gehört Dana.');
  await expect(phones[0].locator('.if-running .alt')).toBeDisabled();

  // Neustart mitten im Spiel: alle bleiben angemeldet, die Auflösung ist offen.
  await server.restartAtReveal(url.split('/').pop());
  for (const p of phones) {
    await p.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(p.locator('body')).toHaveAttribute('data-phase', 'reveal');
    await p.locator('#end').tap();
    await expect(p.locator('#end-title')).toHaveText('Frohes neues Jahr!');
  }
  for (let i = 0; i < 4; i++) await phones[i].locator('#places .place').nth(i).locator('[data-flip]').tap();
  await phones[1].locator('#places .place').nth(0).locator('[data-mission="1"]').tap();
  for (const p of phones) {
    await expect(p.locator('#places li:visible')).toHaveCount(8);
    for (let i = 0; i < 4; i++) await expect(p.locator('#places .place').nth(i)).toContainText(missions[i][0]);
    await expect(p.locator('#places .place').nth(0).locator('[data-mission="1"]')).toHaveText('Aufgeflogen');
  }
  for (let k = 0; k < 3; k++) await phones[3].locator('[data-award]').nth(k).locator('button', { hasText: names[k] }).tap();
  for (const p of phones) await expect(p.locator('.picks [aria-pressed=true]')).toHaveText(names.slice(0, 3));
});

test('ohne Namensliste trägt sich jede Person selbst ein', async ({ server, phone }) => {
  const [a, b, c] = [await phone(), await phone(), await phone()];
  const url = await createGame(server, a);
  await expect(a.locator('#empty')).toBeVisible();
  await join(a, 'Anna');
  await b.goto(url);
  await join(b, 'Ben');
  await c.goto(url);
  await c.locator('#join-name').fill(' ');
  await c.locator('#join .go').tap();
  await expect(c.locator('#join-err')).toHaveText('Schreib zuerst deinen Namen hin.');
  await c.locator('#join-name').fill('anna');
  await c.locator('#join .go').tap();
  await expect(c.locator('#login-title')).toHaveText('Du bist Anna?');
  await c.locator('#s-login [data-close]').tap();
  await join(c, 'Tippfehler');
  await c.locator('#release').tap();
  await c.locator('#confirm-yes').tap();
  await expect(c.locator('.player')).toHaveCount(2);
  await expect(a.locator('.player')).toHaveCount(2);
  await start(a);
  await c.reload();
  await expect(c.locator('#join')).toBeHidden();
  await expect(c.locator('#lead')).toHaveText('Das Spiel läuft schon. Tipp auf deinen Namen.');
});

test('zweites Handy, falsche Zahl, Sperre und Hinweis', async ({ server, phone }) => {
  const [a, b, x] = [await phone(), await phone(), await phone()];
  const url = await createGame(server, a, { names: ['Anna', 'Ben', 'Cem'] });
  const number = await claim(a, 'Anna');
  await b.goto(url);
  await claim(b, 'Ben');
  await x.goto(url);
  await player(x, 'Anna').tap();
  const field = x.locator('#login-number');
  await expect(field).toBeFocused();
  await expect(field).toHaveAttribute('inputmode', 'numeric');
  await field.fill('7');
  await field.press('Enter');
  await expect(x.locator('#login-err')).toHaveText('Die Sicherheitszahl hat zwei Ziffern.');
  const wrong = number === '00' ? '01' : '00';
  for (const text of ['Die Zahl stimmt nicht.', 'Die Zahl stimmt nicht.', 'Zu viele Fehlversuche. Versuch es in 5 Minuten nochmal.']) {
    await field.fill(wrong);
    const answer = x.waitForResponse(/login/);
    await field.press('Enter');
    await answer;
    await expect(x.locator('#login-err')).toHaveText(text);
  }
  await expect(a.locator('#alerts')).toHaveText('3 Fehlversuche mit deinem Namen');
  await a.locator('#number').tap();
  await expect(a.locator('#number-value')).toHaveText(number);
  await a.locator('#s-number .go').tap();
  await a.locator('#start').tap();
  await expect(a.locator('#start-text')).toContainText('Es fehlt noch: Cem.');
});

test('zwei Handys tippen denselben Namen an', async ({ server, phone }) => {
  const [a, b] = [await phone(), await phone()];
  const url = await createGame(server, a, { names: ['Anna', 'Ben'] });
  await b.goto(url);
  for (const p of [a, b]) await player(p, 'Anna').tap();
  await a.locator('#confirm-yes').tap();
  await expect(a.locator('#number-value')).toHaveText(/^\d\d$/);
  await b.locator('#confirm-yes').tap();
  await expect(b.locator('#toast')).toHaveText('Der Name ist schon vergeben.');
  await expect(b.locator('body')).toHaveAttribute('data-me', '');
});

test('die Karte verdeckt sich nach 60 Sekunden und beim Wechsel der App', async ({ server, phone }) => {
  const [a, b] = [await phone(), await phone()];
  const url = await createGame(server, a);
  await join(a, 'Anna');
  await b.goto(url);
  await join(b, 'Ben');
  await start(b);
  await a.clock.install();
  await a.goto(url);
  await a.locator('.player.dealt').tap();
  await expect(a.locator('#s-card')).toBeVisible();
  await a.clock.runFor(59_000);
  await expect(a.locator('#s-card')).toBeVisible();
  await a.clock.runFor(1_500);
  await expect(a.locator('#s-card')).toBeHidden();
  await a.locator('.player.dealt').tap();
  await expect(a.locator('#s-card')).toBeVisible();
  await a.evaluate(() => {
    Object.defineProperty(document, 'hidden', { value: true, configurable: true });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect(a.locator('#s-card')).toBeHidden();
  await expect(a.locator('#s-card h3').first()).toHaveText('');
});

test('im laufenden Spiel fragt die Seite nicht nach', async ({ server, phone }) => {
  const [a, b] = [await phone(), await phone()];
  const url = await createGame(server, a);
  await join(a, 'Anna');
  await b.goto(url);
  await join(b, 'Ben');
  await start(a);
  await a.waitForTimeout(2500);
  let calls = 0;
  a.on('request', r => { if (r.url().includes('/api/')) calls++; });
  await a.waitForTimeout(7000);
  expect(calls).toBe(0);
});

test('Funkloch: Meldung, Wiederholung und kein verlorener Name', async ({ server, phone }) => {
  const a = await phone();
  await createGame(server, a);
  // Der Server bekommt die erste Anfrage, die Antwort geht unterwegs verloren.
  let lost = false;
  await a.route('**/join', async route => {
    if (lost) return route.continue();
    lost = true;
    await route.fetch();
    await route.abort('connectionreset');
  });
  await a.locator('#join-name').fill('Anna');
  await a.locator('#join .go').tap();
  await expect(a.locator('#offline')).toBeVisible();
  await expect(a.locator('#number-value')).toHaveText(/^\d\d$/);
  await a.locator('#s-number .go').tap();
  await expect(a.locator('.player')).toHaveCount(1);
  await expect(a.locator('#offline')).toBeHidden();

  await a.context().setOffline(true);
  await expect(a.locator('#offline')).toBeVisible();
  await a.context().setOffline(false);
  await expect(a.locator('#offline')).toBeHidden();
});

test('teilen, kopieren, QR-Code und Spielkarte', async ({ server, phone }) => {
  const a = await phone({ permissions: ['clipboard-read', 'clipboard-write'] });
  await a.addInitScript(() => { navigator.share = async d => { window.shared = d; }; });
  const url = await createGame(server, a, { theme: 'sommer' });
  await a.locator('#share').tap();
  expect((await a.evaluate(() => window.shared)).url).toBe(url);
  await a.locator('#copy').tap();
  await expect(a.locator('#toast')).toHaveText('Link kopiert.');
  expect(await a.evaluate(() => navigator.clipboard.readText())).toBe(url);
  await a.locator('#qr').tap();
  await expect(a.locator('#s-qr .qr')).toBeVisible();
  await a.keyboard.press('Escape');
  await expect(a.locator('#s-qr')).toBeHidden();

  await a.addInitScript(() => { window.print = () => { window.printed = true; }; });
  await a.locator('#print').tap();
  await expect(a.locator('.paper')).toContainText('Halte die Kamera von deinem Handy auf den Code.');
  await a.locator('#do-print').tap();
  expect(await a.evaluate(() => window.printed)).toBe(true);

  // Groß anzeigen hält den Bildschirm wach. Schließen, Escape und „Zurück“ beenden die Anzeige.
  await a.evaluate(() => {
    window.locks = 0;
    Object.defineProperty(navigator, 'wakeLock', { configurable: true, value: { request: async () => { window.locks++; } } });
  });
  for (const leave of [() => a.locator('#show-end').tap(), () => a.keyboard.press('Escape'), () => a.goBack()]) {
    await a.locator('#show').tap();
    await expect(a.locator('body')).toHaveAttribute('data-show', '');
    await expect(a.locator('.tools')).toBeHidden();
    await expect(a.locator('.scan .qr')).toBeVisible();
    await leave();
    await expect(a.locator('body')).not.toHaveAttribute('data-show');
    await expect(a.locator('.tools')).toBeVisible();
  }
  expect(await a.evaluate(() => window.locks)).toBe(3);

  // Ohne Web Share API bleibt Kopieren übrig.
  const b = await phone();
  await b.addInitScript(() => { delete Navigator.prototype.share; });
  await b.goto(url);
  await expect(b.locator('#share')).toBeHidden();
  await expect(b.locator('#copy')).toBeVisible();
});

test('unbekannter Link', async ({ server, phone }) => {
  const a = await phone();
  const res = await a.goto(`${server.url}/g/aaaaaaaaaaaaaaaaaaaaaaaa`);
  expect(res.status()).toBe(404);
  await expect(a.locator('h1')).toHaveText('Hier ist nichts');
});

test('gleichzeitiges Aufdecken: eine verworfene Antwort friert die Auflösung nicht ein', async ({ server, phone }) => {
  const [a, b] = [await phone(), await phone()];
  const url = await createGame(server, a, { names: ['Anna', 'Ben'] });
  await claim(a, 'Anna');
  await b.goto(url);
  await claim(b, 'Ben');
  await start(b);
  const id = url.split('/').pop();
  await server.restartAtReveal(id);
  for (const p of [a, b]) {
    await p.goto(url);
    await p.locator('#end').tap();
  }
  const gate = () => { let open; const wait = new Promise(r => { open = r; }); return { open, wait }; };
  // Hält genau eine Antwort zurück.
  const hold = async glob => {
    const [arrived, go] = [gate(), gate()];
    let used = false;
    await a.route(glob, async route => {
      if (used) return route.continue();
      used = true;
      const response = await route.fetch();
      arrived.open();
      await go.wait;
      await route.fulfill({ response });
    });
    return { arrived: arrived.wait, release: go.open };
  };
  // Annas Antwort ist unterwegs, während Ben aufdeckt. Eine Abfrage kennt schon beides,
  // kommt aber erst nach Annas Antwort an und wird deshalb verworfen.
  const flip = (p, i) => p.locator('#places .place').nth(i).locator('[data-flip]').tap();
  const own = await hold(`**/api/g/${id}/*`);
  await flip(a, 0);
  await own.arrived;
  await flip(b, 1);
  await expect(b.locator('#places li:visible')).toHaveCount(4);
  const poll = await hold(`**/api/g/${id}`);
  await poll.arrived;
  own.release();
  await expect(a.locator('#places li:visible')).toHaveCount(2);
  poll.release();
  await expect(a.locator('#places li:visible')).toHaveCount(4, { timeout: 10_000 });
});

const base = require('@playwright/test');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');

const root = path.join(__dirname, '..');
const binary = process.env.SERVER || path.join(root, 'bin', 'server');

class Server {
  constructor(port, env = {}) {
    this.env = env;
    this.port = port;
    this.url = `http://localhost:${port}`;
    this.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'gm-e2e-'));
  }

  async start() {
    this.process = spawn(binary, [], {
      env: {
        PUBLIC_URL: this.url, LISTEN_ADDR: `127.0.0.1:${this.port}`, DATA_DIR: this.dir, TRUST_PROXY: 'true',
        MISSIONS_FILE: path.join(root, 'internal/missions/testdata/zwoelf.json'), ...this.env,
      },
      stdio: 'ignore',
    });
    for (let i = 0; i < 100; i++) {
      try {
        if ((await fetch(`${this.url}/readyz`)).ok) return;
      } catch { /* noch nicht bereit */ }
      await new Promise(r => setTimeout(r, 50));
    }
    throw new Error('Server startet nicht');
  }

  async stop() {
    const done = new Promise(r => this.process.once('exit', r));
    this.process.kill('SIGTERM');
    await done;
  }

  // Startet neu und stellt dabei die Auflösungszeit eines Spiels in die Vergangenheit.
  async restartAtReveal(id) {
    await this.stop();
    const file = path.join(this.dir, `${id}.json`);
    const game = JSON.parse(fs.readFileSync(file));
    game.revealAt = new Date(Date.now() - 1000).toISOString();
    fs.writeFileSync(file, JSON.stringify(game));
    await this.start();
  }
}

const freePort = () => new Promise((resolve, reject) => {
  const s = net.createServer().once('error', reject).listen(0, '127.0.0.1', () => {
    const { port } = s.address();
    s.close(() => resolve(port));
  });
});

let address = 0;

exports.expect = base.expect;
exports.test = base.test.extend({
  server: [async ({}, use) => {
    const s = new Server(await freePort());
    await s.start();
    await use(s);
    await s.stop();
    fs.rmSync(s.dir, { recursive: true });
  }, { scope: 'worker' }],

  // Derselbe Server mit offenen Spielen auf der Startseite.
  listing: async ({}, use) => {
    const s = new Server(await freePort(), { LIST_GAMES: 'true' });
    await s.start();
    await use(s);
    await s.stop();
    fs.rmSync(s.dir, { recursive: true });
  },

  // Ein Handy ist ein eigener Browserkontext mit eigener Adresse für das Ratenlimit.
  phone: async ({ browser }, use) => {
    const open = [];
    const errors = [];
    await use(async (options = {}) => {
      const n = ++address;
      const context = await browser.newContext({
        hasTouch: true, isMobile: true, locale: 'de-DE', timezoneId: 'Europe/Berlin', viewport: { width: 390, height: 844 },
        extraHTTPHeaders: { 'X-Forwarded-For': `10.${process.env.TEST_WORKER_INDEX}.${n >> 8}.${n & 255}` }, ...options,
      });
      open.push(context);
      const page = await context.newPage();
      page.on('pageerror', e => errors.push(e.message));
      page.on('console', m => { if (/Content Security Policy/.test(m.text())) errors.push(m.text()); });
      page.on('dialog', d => { errors.push(`Dialog: ${d.message()}`); d.dismiss(); });
      return page;
    });
    for (const c of open) await c.close();
    base.expect(errors).toEqual([]);
  },
});

exports.createGame = async (server, page, { names = [], theme = 'party', title = '' } = {}) => {
  await page.goto(server.url);
  if (title) await page.locator('#title').fill(title);
  await page.locator(`.theme[data-theme=${theme}]`).tap();
  if (names.length) {
    await page.locator('#names-box summary').tap();
    const fields = page.locator('#names input');
    while (await fields.count() < names.length) await page.locator('#add').tap();
    for (let i = 0; i < names.length; i++) await fields.nth(i).fill(names[i]);
  }
  await page.locator('#create').tap();
  await page.waitForURL(/\/g\/[a-z2-7]{24}$/);
  return page.url();
};

// „Ben“ steckt auch in „vergeben“, deshalb zählt nur der genaue Name.
const player = (page, name) => page.locator('.player', { has: page.locator('b').getByText(name, { exact: true }) });
exports.player = player;

// Wählt einen Namen aus der Liste und liefert die Sicherheitszahl.
exports.claim = async (page, name) => {
  await player(page, name).tap();
  await page.locator('#confirm-yes').tap();
  return readNumber(page);
};

// Trägt einen neuen Namen ein und liefert die Sicherheitszahl.
exports.join = async (page, name) => {
  await page.locator('#join-name').fill(name);
  await page.locator('#join .go').tap();
  return readNumber(page);
};

async function readNumber(page) {
  const value = page.locator('#number-value');
  await base.expect(value).toHaveText(/^\d\d$/);
  const number = await value.textContent();
  await page.locator('#s-number .go').tap();
  return number;
}

exports.start = async page => {
  await page.locator('#start').tap();
  await page.locator('#start-form .go').tap();
  await base.expect(page.locator('body')).toHaveAttribute('data-phase', 'running');
};

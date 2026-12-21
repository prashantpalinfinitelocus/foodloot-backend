// Unit tests for the request guards, with a fake Koa context. Run: npm test (node --test).
const test = require('node:test');
const assert = require('node:assert/strict');

const load = (name, env = {}) => {
  for (const k of ['ALLOWED_HOSTS', 'EDGE_IP_ENABLED']) delete process.env[k];
  Object.assign(process.env, env);
  return require(`../src/middlewares/${name}.js`);
};

const ctxFor = ({ method = 'GET', path = '/api/x', host, headers = {} } = {}) => {
  const lower = Object.fromEntries(Object.entries(headers).map(([k, v]) => [k.toLowerCase(), v]));
  return {
    method, path, status: 404, body: undefined, headers: {},
    req: { headers: { ...(host === undefined ? {} : { host }), ...lower } },
    get(name) { return lower[name.toLowerCase()] || ''; },
    set(k, v) { this.headers[k] = v; },
  };
};

const run = async (mw, ctx) => {
  let passed = false;
  await mw(ctx, async () => { passed = true; });
  return passed;
};

test('method-guard: 405 with Allow for TRACE, TRACK and unknown methods; the rest pass', async () => {
  const mw = load('method-guard')();
  for (const method of ['TRACE', 'TRACK', 'CONNECT', 'FOO']) {
    const ctx = ctxFor({ method });
    assert.equal(await run(mw, ctx), false, method);
    assert.equal(ctx.status, 405);
    assert.match(ctx.headers.Allow, /GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS/);
  }
  for (const method of ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS']) {
    assert.equal(await run(mw, ctxFor({ method })), true, method);
  }
});

test('host-guard: unset ALLOWED_HOSTS is a no-op', async () => {
  const mw = load('host-guard')();
  assert.equal(await run(mw, ctxFor({ host: 'evil.example' })), true);
});

test('host-guard: allows listed hosts (any port, any case), loopback and /_health; refuses the rest', async () => {
  const mw = load('host-guard', { ALLOWED_HOSTS: 'host1.example.com, Site.Example.com' })();
  for (const host of ['host1.example.com', 'host1.example.com:443', 'site.example.com', 'localhost:1337', '127.0.0.1:1337', '[::1]:1337']) {
    assert.equal(await run(mw, ctxFor({ host })), true, host);
  }
  assert.equal(await run(mw, ctxFor({ host: 'evil.example', path: '/_health' })), true);
  for (const host of ['evil.example', 'host1.example.com.evil.com', 'host2.example.com', undefined]) {
    const ctx = ctxFor({ host });
    assert.equal(await run(mw, ctx), false, String(host));
    assert.equal(ctx.status, 421);
    assert.equal(ctx.body.error.status, 421);
  }
});

test('host-guard: X-Forwarded-Host is never trusted', async () => {
  const mw = load('host-guard', { ALLOWED_HOSTS: 'host1.example.com' })();
  assert.equal(await run(mw, ctxFor({ host: 'evil.example', headers: { 'X-Forwarded-Host': 'host1.example.com' } })), false);
  assert.equal(await run(mw, ctxFor({ host: 'host1.example.com', headers: { 'X-Forwarded-Host': 'evil.example' } })), true);
});

const hit = async (mw, headers, method = 'GET') => {
  const ctx = ctxFor({ method, headers });
  const passed = await run(mw, ctx);
  return { passed, status: ctx.status };
};

test('rate-limit: a spoofed X-Client-IP is ignored unless EDGE_IP_ENABLED=true', async () => {
  const mw = load('rate-limit')({ reads: 2, writes: 2, logins: 2 });
  const xff = '203.0.113.7, 34.120.77.126';
  const results = [];
  for (const spoof of ['9.9.9.1', '9.9.9.2', '9.9.9.3']) results.push((await hit(mw, { 'X-Client-IP': spoof, 'X-Forwarded-For': xff })).passed);
  assert.deepEqual(results, [true, true, false], 'same visitor despite new X-Client-IP each time');
  // a lone X-Client-IP with no load balancer entry is not a visitor at all
  for (let i = 0; i < 5; i++) assert.equal((await hit(mw, { 'X-Client-IP': '9.9.9.9' })).passed, true);
});

test('rate-limit: X-Client-IP is the visitor when EDGE_IP_ENABLED=true', async () => {
  const mw = load('rate-limit', { EDGE_IP_ENABLED: 'true' })({ reads: 1, writes: 1, logins: 1 });
  assert.equal((await hit(mw, { 'X-Client-IP': '1.1.1.1' })).passed, true);
  assert.equal((await hit(mw, { 'X-Client-IP': '1.1.1.1' })).passed, false);
  assert.equal((await hit(mw, { 'X-Client-IP': '2.2.2.2' })).passed, true);
});

test('rate-limit: spoofed leading X-Forwarded-For entries are ignored', async () => {
  const mw = load('rate-limit')({ reads: 1, writes: 1, logins: 1 });
  assert.equal((await hit(mw, { 'X-Forwarded-For': '6.6.6.1, 203.0.113.9, 34.0.0.1' })).passed, true);
  assert.equal((await hit(mw, { 'X-Forwarded-For': '6.6.6.2, 203.0.113.9, 34.0.0.1' })).passed, false);
});

// Per-client request limits for traffic that comes through the load balancer (it supplies the visitor's address). Calls made
// from our own services (the front end and the backend reach this service directly, with no visitor address) are not
// counted, so the website's content fetches cannot use up a visitor's allowance. Defaults: 90 reads and 10 writes a
// minute, and 10 admin login attempts a minute.
const WINDOW_MS = 60 * 1000;

module.exports = (config = {}) => {
  const reads = Number(config.reads ?? 90);
  const writes = Number(config.writes ?? 10);
  const logins = Number(config.logins ?? 10);
  const buckets = new Map();
  let swept = Date.now();

  const take = (key, limit) => {
    const now = Date.now();
    if (now - swept > WINDOW_MS) {
      for (const [k, b] of buckets) if (now > b.reset) buckets.delete(k);
      swept = now;
    }
    let b = buckets.get(key);
    if (!b || now > b.reset) {
      b = { n: 0, reset: now + WINDOW_MS };
      buckets.set(key, b);
    }
    b.n += 1;
    return b.n <= limit ? 0 : Math.ceil((b.reset - now) / 1000);
  };

  // X-Client-IP is typed by the caller unless the load balancer overwrites it, so it is read only when EDGE_IP_ENABLED=true
  // (the same switch the website uses). Otherwise a caller could send a new one on every request and never be limited.
  const edgeIp = process.env.EDGE_IP_ENABLED === 'true';

  // The visitor's address: the load balancer's X-Client-IP when trusted, else the entry it appends to
  // X-Forwarded-For just before its own address ("<client>, <lb>"). Anything earlier in the list is client-supplied, and a
  // single entry means a direct call from one of our services.
  const clientIp = (ctx) => {
    if (edgeIp) {
      const direct = ctx.get('x-client-ip');
      if (direct) return direct;
    }
    const parts = ctx.get('x-forwarded-for').split(',').map((p) => p.trim()).filter(Boolean);
    return parts.length >= 2 ? parts[parts.length - 2] : '';
  };

  return async (ctx, next) => {
    const ip = clientIp(ctx);
    if (!ip || ctx.method === 'OPTIONS') return next();
    const read = ctx.method === 'GET' || ctx.method === 'HEAD';
    const isLogin = ctx.path.endsWith('/admin/login') || ctx.path.endsWith('/admin/forgot-password') || ctx.path.endsWith('/admin/reset-password');
    const wait = isLogin ? take(`${ip}|login`, logins) : take(`${ip}|${read ? 'r' : 'w'}`, read ? reads : writes);
    if (wait) {
      ctx.status = 429;
      ctx.set('Retry-After', String(wait));
      ctx.body = { data: null, error: { status: 429, name: 'TooManyRequestsError', message: 'Too many requests, please slow down.' } };
      return;
    }
    return next();
  };
};

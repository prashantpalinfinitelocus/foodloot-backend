// Turns away a request whose Host header is not one of ours, so a forged Host cannot steer links, caches or redirects
// (Strapi builds admin and upload URLs from the request). ALLOWED_HOSTS is a comma separated list; unset leaves the
// check off (local runs, docker-compose). Only the real Host header is read: X-Forwarded-Host is never trusted, and ctx.host
// is avoided because Koa would prefer that header when proxy mode is on.
const ALWAYS_ALLOWED = ['localhost', '127.0.0.1', '::1'];
const HEALTH_PATH = '/_health';

const hostOnly = (raw) => {
  const host = String(raw || '').trim().toLowerCase();
  // "[::1]:1337" -> "::1"; "name:8080" -> "name"; a bare IPv6 without brackets has several colons and is left alone.
  const bracketed = /^\[([^\]]+)\](?::\d+)?$/.exec(host);
  if (bracketed) return bracketed[1];
  return host.split(':').length === 2 ? host.split(':')[0] : host;
};

module.exports = () => {
  const configured = (process.env.ALLOWED_HOSTS || '').split(',').map(hostOnly).filter(Boolean);
  if (configured.length === 0) return (ctx, next) => next();
  const allowed = new Set([...ALWAYS_ALLOWED, ...configured]);

  return async (ctx, next) => {
    if (ctx.path === HEALTH_PATH || allowed.has(hostOnly(ctx.req.headers.host))) return next();
    ctx.status = 421;
    ctx.set('Cache-Control', 'no-store');
    ctx.body = { data: null, error: { status: 421, name: 'MisdirectedRequestError', message: 'Invalid host.' } };
  };
};

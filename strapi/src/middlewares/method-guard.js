// Answers a method nothing here uses (TRACE, TRACK, anything made up) with 405 and an Allow header; Koa would answer
// TRACE with 501. PUT and DELETE stay allowed because Strapi's admin and Content API use them.
const ALLOWED = ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'];
const ALLOW_HEADER = ALLOWED.join(', ');

module.exports = () => async (ctx, next) => {
  if (!ALLOWED.includes(ctx.method)) {
    ctx.status = 405;
    ctx.set('Allow', ALLOW_HEADER);
    ctx.set('Cache-Control', 'no-store');
    ctx.body = { data: null, error: { status: 405, name: 'MethodNotAllowedError', message: 'Method not allowed.' } };
    return;
  }
  return next();
};

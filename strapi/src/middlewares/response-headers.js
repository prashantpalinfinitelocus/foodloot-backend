// Headers every response carries (the API, the admin and errors): no X-Powered-By, no caching of JSON or HTML, and the
// browser protections Strapi's security middleware does not set on its own.
module.exports = () => async (ctx, next) => {
  try {
    await next();
  } finally {
    ctx.remove('X-Powered-By');
    // A browser only needs CORS headers when it sent an Origin; never advertise a wildcard.
    if (!ctx.get('Origin') || ctx.response.get('Access-Control-Allow-Origin') === '*') ctx.remove('Access-Control-Allow-Origin');
    ctx.set('Referrer-Policy', 'no-referrer');
    ctx.set('Permissions-Policy', 'camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=()');
    ctx.set('Cross-Origin-Opener-Policy', 'same-origin');
    ctx.set('X-Permitted-Cross-Domain-Policies', 'none');
    if (ctx.path.startsWith('/api/')) {
      // Pure JSON: nothing may load, so the strict policy applies (the admin UI keeps Strapi's own policy).
      ctx.set('Content-Security-Policy', "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'");
    }
    const type = String(ctx.response.get('Content-Type') || '');
    if (/json|html/i.test(type) || ctx.status >= 400) {
      ctx.set('Cache-Control', 'no-store, no-cache, must-revalidate, max-age=0');
      ctx.set('Pragma', 'no-cache');
      ctx.set('Expires', '0');
    }
  }
};

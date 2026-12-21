// Security middleware stack. Media is served from Google Cloud Storage, so the CSP lets the admin preview its images.
// CORS only allows our own origins (CORS_ALLOWED_ORIGINS, comma separated); the front end and the backend call this
// service server to server, so they do not need CORS at all.
module.exports = ({ env }) => [
  // Refuse unknown methods and Host values before anything else runs (see each file).
  'global::method-guard',
  'global::host-guard',
  'global::response-headers',
  'global::strip-prefix',
  'strapi::logger',
  'strapi::errors',
  {
    name: 'strapi::security',
    config: {
      contentSecurityPolicy: {
        useDefaults: true,
        directives: {
          'connect-src': ["'self'", 'https:'],
          'img-src': ["'self'", 'data:', 'blob:', 'storage.googleapis.com', '*.storage.googleapis.com'],
          'media-src': ["'self'", 'data:', 'blob:', 'storage.googleapis.com', '*.storage.googleapis.com'],
          'frame-ancestors': ["'none'"],
          upgradeInsecureRequests: null,
        },
      },
      frameguard: { action: 'deny' },
      referrerPolicy: { policy: 'no-referrer' },
    },
  },
  { name: 'strapi::cors', config: { origin: env('CORS_ALLOWED_ORIGINS', 'http://localhost:3000').split(',').map((o) => o.trim()).filter(Boolean), credentials: false } },
  { name: 'global::rate-limit', config: { reads: env.int('RATE_LIMIT_READ_PER_MIN', 90), writes: env.int('RATE_LIMIT_WRITE_PER_MIN', 10), logins: env.int('RATE_LIMIT_LOGIN_PER_MIN', 10) } },
  'strapi::query',
  'strapi::body',
  'strapi::session',
  'strapi::favicon',
  'strapi::public',
];

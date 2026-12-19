'use strict';

const READ_ACTIONS = {
  'api::campaign.campaign': ['find'],
  'api::partner-content.partner-content': ['find', 'findOne'],
  'api::faq.faq': ['find', 'findOne'],
};

const PARTNERS = [
  { slug: 'dominos', name: "Domino's", brandColor: '#006491', redeemUrl: 'https://www.dominos.co.in/', sortOrder: 1 },
  { slug: 'mcdonalds', name: "McDonald's", brandColor: '#DA291C', redeemUrl: 'https://www.mcdonaldsindia.com/', sortOrder: 2 },
  { slug: 'wow-momo', name: 'Wow! Momo', brandColor: '#7B1E3A', redeemUrl: 'https://www.wowmomo.com/', sortOrder: 3 },
];

const FAQS = [
  { question: 'How do I earn points?', answer: 'Enter the unique code under the cap of your Coca-Cola bottle. Every valid code adds points to your wallet.', category: 'codes', sortOrder: 1 },
  { question: 'How many codes can I enter in a day?', answer: 'Up to two codes a day. The limit resets at midnight IST.', category: 'codes', sortOrder: 2 },
  { question: 'Where do I use my reward?', answer: 'Open My wins, copy the coupon code and apply it on the partner app or website before the expiry date.', category: 'rewards', sortOrder: 3 },
  { question: 'What is the Loot?', answer: 'Reach the points goal to unlock one Loot: three coupons worth Rs 3,333 each at a partner of your choice.', category: 'loot', sortOrder: 4 },
];

async function ensureAdmin(strapi) {
  const email = process.env.CMS_ADMIN_EMAIL;
  const password = process.env.CMS_ADMIN_PASSWORD;
  if (!email || !password) return;
  const existing = await strapi.db.query('admin::user').findOne({ where: { email } });
  if (existing) return;
  const role = await strapi.admin.services.role.getSuperAdmin();
  await strapi.admin.services.user.create({
    email, firstname: 'Test', lastname: 'Admin', password, isActive: true, roles: [role.id],
  });
  strapi.log.info(`Created CMS admin ${email}`);
}

async function openPublicRead(strapi) {
  const role = await strapi.db.query('plugin::users-permissions.role').findOne({ where: { type: 'public' } });
  if (!role) return;
  const permissions = strapi.db.query('plugin::users-permissions.permission');
  for (const [uid, actions] of Object.entries(READ_ACTIONS)) {
    for (const action of actions) {
      const name = `${uid}.${action}`;
      const found = await permissions.findOne({ where: { action: name, role: role.id } });
      if (!found) await permissions.create({ data: { action: name, role: role.id } });
    }
  }
}

async function seedContent(strapi) {
  const create = (uid, data) => strapi.documents(uid).create({ data, status: 'published' });

  if (!(await strapi.documents('api::campaign.campaign').findFirst())) {
    await create('api::campaign.campaign', {
      name: "Food Loot '27", tagline: 'Scan. Earn. Eat free.', lootAmountInr: 9999, lootPoints: 54600,
      validTill: '2027-06-30', dailyCodeLimit: 2, supportEmail: 'support@foodloot.in', supportPhone: '1800-000-0000',
    });
  }
  if ((await strapi.documents('api::partner-content.partner-content').count({})) === 0) {
    for (const partner of PARTNERS) await create('api::partner-content.partner-content', partner);
  }
  if ((await strapi.documents('api::faq.faq').count({})) === 0) {
    for (const faq of FAQS) await create('api::faq.faq', faq);
  }
}

module.exports = {
  register() {},
  async bootstrap({ strapi }) {
    await ensureAdmin(strapi);
    await openPublicRead(strapi);
    await seedContent(strapi);
  },
};

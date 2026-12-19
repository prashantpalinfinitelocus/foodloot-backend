'use strict';

/**
 * need-help service
 */

const { createCoreService } = require('@strapi/strapi').factories;

module.exports = createCoreService('api::need-help.need-help');

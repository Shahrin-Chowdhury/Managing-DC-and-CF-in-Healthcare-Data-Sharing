'use strict';

// Row 2.7, arm "reference". All logic is in _sroWorkload.js.
const { SroWorkload } = require('./_sroWorkload');

module.exports.createWorkloadModule = () => new SroWorkload('reference');

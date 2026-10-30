'use strict';

// Row 2.7, arm "blocked". All logic is in _sroWorkload.js.
const { SroWorkload } = require('./_sroWorkload');

module.exports.createWorkloadModule = () => new SroWorkload('blocked');

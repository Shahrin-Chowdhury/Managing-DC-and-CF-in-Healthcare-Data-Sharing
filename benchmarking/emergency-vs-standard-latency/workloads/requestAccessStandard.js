'use strict';

// EPSL-1, path "standard": data_access.RequestAccess, consent branch (HealthState NORMAL).
const { EpslWorkload } = require('./_epslWorkload');

module.exports.createWorkloadModule = () => new EpslWorkload('standard');

'use strict';

// EPSL-1, path "emergency": data_access.RequestAccess, break-glass branch (HealthState CRITICAL).
const { EpslWorkload } = require('./_epslWorkload');

module.exports.createWorkloadModule = () => new EpslWorkload('emergency');

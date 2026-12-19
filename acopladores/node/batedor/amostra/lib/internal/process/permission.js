'use strict';

const {
  ObjectFreeze,
} = primordials;

const permission = internalBinding('permission');
const { validateString } = require('internal/validators');
let _permission;

module.exports = ObjectFreeze({
  __proto__: null,
  isEnabled() {
    if (_permission === undefined) {
      _permission = process.permission !== undefined;
    }
    return _permission;
  },
  has(scope, reference) {
    validateString(scope, 'scope');
    return permission.has(scope, reference);
  },
});

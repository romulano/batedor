'use strict';

const { NodeError } = require('internal/errors');

function deprecate(fn, code) {
  let avisou = false;
  return function deprecated(...args) {
    if (!avisou) {
      avisou = true;
      process.emitWarning(new NodeError(code, 'obsoleto'));
    }
    return fn.apply(this, args);
  };
}

exports.deprecate = deprecate;
exports.isError = function isError(e) {
  return e instanceof Error;
};

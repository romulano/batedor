'use strict';
const c = require('../lib/comum');
const { indexar } = require('../lib/indice');

module.exports = () => {
  const t0 = Date.now();
  const r = indexar(c.dirAlvo(), c.dirSaida());
  const parser = require(require('node:path').join(c.raizAcoplador(), 'parser/node_modules/@babel/parser/package.json'));
  c.responder({ ...r, segundos: (Date.now() - t0) / 1000, node: process.versions.node, parser: `@babel/parser ${parser.version}` });
};

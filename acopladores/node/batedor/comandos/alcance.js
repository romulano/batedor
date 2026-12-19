'use strict';
const path = require('node:path');
const c = require('../lib/comum');
const { alcance } = require('../lib/alcance');

module.exports = () => {
  const r = alcance(c.dirAlvo());
  c.gravar(path.join(c.dirSaida(), 'alcance.json'), JSON.stringify(r));
  c.responder({ marcas: r.marcas.length, fontes_lidas: r.fontes_lidas });
};

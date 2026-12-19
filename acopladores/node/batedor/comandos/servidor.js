'use strict';
/** servidor ARQ: sobe /poc/ARQ (um servidor HTTP em JavaScript que lê PORT) em primeiro plano. */
const c = require('../lib/comum');
const lab = require('../lib/lab');

module.exports = async (args) => {
  const max = Number(c.campo('lab.max_workers', 1));
  const w = Number(process.env.BATEDOR_WORKERS || 1);
  if (!(w >= 1 && w <= max)) c.falhar(`BATEDOR_WORKERS fora de 1–${max}`, 2);
  process.exit(await lab.servidor(lab.arquivoPoc(args[0])));
};

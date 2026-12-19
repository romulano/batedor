'use strict';
/**
 * executar ARQ: roda o PoC /poc/ARQ no lab (/app só leitura, /lab opcional), sem rede (quem monta a
 * rede é o Batedor). A saída do PoC passa direto e o código de saída É o do PoC — 124 quando
 * estoura BATEDOR_TEMPO. Quem julga é o Batedor, pelos marcadores com o nonce.
 *
 * executar --conferir: JSON com o node da imagem, as extensões (nenhuma) e a versão do alvo no lab.
 */
const c = require('../lib/comum');
const lab = require('../lib/lab');

module.exports = async (args) => {
  if ((process.env.BATEDOR_EXTENSOES || '').trim() !== '') c.falhar('este acoplador não tem extensões', 2);
  if (args[0] === '--conferir') c.responder(lab.conferirVersao());
  const arq = lab.arquivoPoc(args[0]);
  process.exit(await lab.executarPoC(arq));
};

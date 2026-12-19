'use strict';
/**
 * preparar-lab: monta o lab de UMA tag (única etapa com rede), pelo modo do manifesto (lib/lab.js).
 * `preparar-lab extra`: pacotes pedidos pelo lab sob medida, num node_modules à parte.
 * Depois do preparo, o portão de plataforma: o lab tem de CARREGAR neste ambiente (AUTOLOAD_OK).
 */
const path = require('node:path');
const c = require('../lib/comum');
const lab = require('../lib/lab');

module.exports = async (args) => {
  const saida = c.dirSaida();
  const versao = lab.versaoDaTag();
  const tempo = Math.max(60, Number(process.env.BATEDOR_TEMPO || 2400));
  if (args[0] === 'extra') {
    const r = lab.prepararExtra(saida, versao, tempo);
    c.responder(r, r.estado === 'pronto' ? 0 : 1);
  }
  const m = lab.modo();
  let r;
  if (m === 'binario_node') r = await lab.prepararBinarioNode(saida, versao, tempo);
  else if (m === 'projeto_npm') r = lab.prepararProjetoNpm(c.dirAlvo(), saida, versao, tempo);
  else r = lab.prepararPacotesNpm(saida, versao, tempo);
  if (r.estado !== 'pronto') c.responder(r, 1);
  const app = path.join(saida, 'app');
  const [ok, conferido] = lab.conferirCarga(app);
  if (!ok) {
    c.responder({ estado: 'falhou', onde: 'carga do lab no node', saida: conferido,
      o_que_significa: 'o lab instalado não carrega; o PoC morreria antes de exercitar qualquer coisa' }, 1);
  }
  const inst = lab.instalados(app, versao);
  c.gravar(path.join(saida, 'instalados.json'), JSON.stringify(inst, null, 2));
  c.responder({ ...r, estado: 'pronto', modo: m, tag: process.env.BATEDOR_TAG || '', versao, runtime: lab.rotuloRuntime(m === 'binario_node' ? versao : process.versions.node),
    autoload: conferido, pacotes: Object.keys(inst).length });
};

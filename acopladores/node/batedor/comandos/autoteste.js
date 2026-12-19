'use strict';
/**
 * Autoteste de conformidade: roda os comandos declarados sobre a AMOSTRA que a própria imagem traz
 * e grava as saídas em /saida, junto com o que a amostra deve produzir (amostra/esperado.json). O
 * Batedor confere o formato, compara com o esperado e roda os controles no lab da amostra.
 *
 * Lab da amostra, sem rede: binario_node usa o node da própria imagem (link em app/bin/node);
 * os outros modos copiam /batedor/amostra-lab, montado no build da imagem.
 */
const fs = require('node:fs');
const path = require('node:path');
const c = require('../lib/comum');

module.exports = () => {
  const saida = c.dirSaida();
  const raiz = c.raizAcoplador();
  const amostra = path.join(raiz, 'amostra');
  const verificacoes = [];
  const ok = (nome, passou, detalhe) => verificacoes.push({ nome, resultado: passou ? 'passou' : 'reprovou', detalhe });

  const ruins = [];
  const compila = (nome, p) => {
    try {
      c.rxManifesto(String(p));
    } catch {
      ruins.push(nome);
    }
  };
  for (const [n, p] of Object.entries(c.campo('mapa.sinais', {}) || {})) compila(`sinal ${n}`, p);
  (c.campo('mapa.sinks', []) || []).forEach((s, i) => compila(`sink ${i}`, s.regex || ''));
  if (c.campo('alcance.referencia') !== null) compila('alcance.referencia', c.campo('alcance.referencia'));
  ok('regex_do_manifesto', ruins.length === 0, ruins.length === 0 ? 'todos compilam (JS /u)' : 'não compilam: ' + ruins.join(', '));

  const declarados = c.campo('comandos', []) || [];
  if (declarados.includes('indexar')) {
    const { indexar } = require('../lib/indice');
    const r = indexar(amostra, saida);
    ok('indexar_amostra', r.erros === 0 && r.no_esqueleto > 0,
      `${r.no_esqueleto} arquivos no esqueleto, ${r.simbolos} símbolos, ${r.chamadas} chamadas, ${r.erros} erros`);
  }
  if (declarados.includes('alcance')) {
    const { alcance } = require('../lib/alcance');
    const a = alcance(amostra);
    c.gravar(path.join(saida, 'alcance.json'), JSON.stringify(a));
    ok('alcance_amostra', a.marcas.length > 0, `${a.marcas.length} marcas`);
  }
  if (declarados.includes('preparar-lab')) {
    const lab = require('../lib/lab');
    const dirLab = path.join(saida, 'lab-amostra');
    const app = path.join(dirLab, 'app');
    lab.apagarArvore(dirLab);
    fs.mkdirSync(app, { recursive: true, mode: 0o750 });
    let versao;
    if (lab.modo() === 'binario_node') {
      fs.mkdirSync(path.join(app, 'bin'));
      fs.symlinkSync(process.execPath, path.join(app, 'bin', 'node'));
      versao = process.versions.node;
    } else {
      const fonte = path.join(raiz, 'amostra-lab');
      if (!fs.existsSync(fonte)) {
        ok('lab_amostra', false, 'a imagem não traz /batedor/amostra-lab');
      } else {
        lab.copiarArvore(fonte, app);
      }
      versao = String((lab.lerJSON(path.join(app, 'package.json')) || {}).version || '0.0.0');
    }
    const [okA, conf] = lab.conferirCarga(app);
    ok('lab_amostra', okA, okA ? conf : 'o lab da amostra não carrega: ' + conf);
    c.gravar(path.join(dirLab, 'instalados.json'), JSON.stringify(lab.instalados(app, versao)));
    fs.mkdirSync(path.join(saida, 'controle'), { recursive: true, mode: 0o750 });
    const controles = c.campo('lab.controles', {}) || {};
    const faltam = [];
    for (const [nome, rel] of Object.entries(controles)) {
      try {
        fs.copyFileSync(path.join(raiz, rel), path.join(saida, 'controle', path.basename(rel)));
      } catch {
        faltam.push(nome);
      }
    }
    ok('controles_presentes', faltam.length === 0,
      faltam.length === 0 ? `${Object.keys(controles).length} controles` : 'faltam: ' + faltam.join(', '));
  }
  // Prompts: copiados para /saida/prompts/<chave>.txt; quem confere marcadores e campos é o Batedor.
  const prompts = c.campo('prompts', {}) || {};
  if (Object.keys(prompts).length > 0) {
    fs.mkdirSync(path.join(saida, 'prompts'), { recursive: true, mode: 0o750 });
    const faltam = [];
    for (const [chave, rel] of Object.entries(prompts)) {
      try {
        if (!/^[a-z_]+\.[a-z_]+$/.test(chave)) throw new Error('chave');
        fs.copyFileSync(path.join(raiz, rel), path.join(saida, 'prompts', chave + '.txt'));
      } catch {
        faltam.push(chave);
      }
    }
    ok('prompts_presentes', faltam.length === 0,
      faltam.length === 0 ? `${Object.keys(prompts).length} prompts` : 'faltam: ' + faltam.join(', '));
  }
  const esperado = path.join(amostra, 'esperado.json');
  if (fs.existsSync(esperado)) c.gravar(path.join(saida, 'esperado.json'), fs.readFileSync(esperado));
  const passou = verificacoes.every((v) => v.resultado === 'passou');
  c.responder({ verificacoes, passou }, passou ? 0 : 1);
};

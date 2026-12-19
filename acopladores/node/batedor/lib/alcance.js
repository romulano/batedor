'use strict';
/**
 * Alcance padrão lido do PRÓPRIO código da tag, declarado no manifesto (porte de
 * acopladores/php-base/batedor/lib/alcance.php). O acoplador devolve as MARCAS na ordem em que se
 * aplicam; quem decide o nível final (maior peso vence) e propaga pela herança é o Batedor.
 *
 * Fontes aceitas em `alcance.fontes` (na ordem):
 *   {"arquivo": "...", "metodo": "nome", "nivel": "..."}  referências no corpo da função/método
 *   {"arquivo": "...", "nivel": "..."}                    referências no arquivo inteiro
 *   {"lista": ["arquivo", ...], "nivel": "..."}            arquivos fixos
 * `alcance.referencia` é um regex com UM grupo (o caminho citado, ex.: o de um require) e
 * `alcance.arquivo_da_classe` o molde do arquivo com {caminho}.
 */
const fs = require('node:fs');
const path = require('node:path');
const c = require('./comum');

function escapar(s) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** Fim do bloco que abre no primeiro "{" a partir de `ini` (pula strings, comentários e template). */
function fimDoBloco(texto, ini) {
  const abre = texto.indexOf('{', ini);
  if (abre < 0) return -1;
  let prof = 0;
  for (let i = abre; i < texto.length; i++) {
    const ch = texto[i];
    if (ch === '/' && texto[i + 1] === '/') {
      const nl = texto.indexOf('\n', i);
      i = nl < 0 ? texto.length : nl;
    } else if (ch === '/' && texto[i + 1] === '*') {
      const f = texto.indexOf('*/', i + 2);
      i = f < 0 ? texto.length : f + 1;
    } else if (ch === '"' || ch === "'" || ch === '`') {
      for (i++; i < texto.length && texto[i] !== ch; i++) {
        if (texto[i] === '\\') i++;
      }
    } else if (ch === '{') {
      prof++;
    } else if (ch === '}') {
      prof--;
      if (prof === 0) return i + 1;
    }
  }
  return -1;
}

/** Corpo de uma função/método: `function m(`, `m(...) {`, `m = function`, `m: (...) =>`. */
function corpoDoMetodo(texto, metodo) {
  const m = escapar(metodo);
  const rx = new RegExp(`(?:function\\s*\\*?\\s*${m}\\s*\\(|(?:^|[\\s.,{])${m}\\s*[:=]\\s*(?:async\\s+)?(?:function\\b[^(]*)?\\(|^[ \\t]*(?:static\\s+|async\\s+)*${m}\\s*\\([^)]*\\)\\s*\\{)`, 'mu');
  const a = rx.exec(texto);
  if (!a) return null;
  const ini = a.index + a[0].length;
  const fim = fimDoBloco(texto, ini);
  if (fim > 0) return texto.slice(ini, fim);
  return Array.from(texto.slice(ini)).slice(0, Number(c.campo('alcance.corte_sem_fim', 6000))).join('');
}

function arquivoDaClasse(ref) {
  const molde = String(c.campo('alcance.arquivo_da_classe', '{caminho}.js'));
  return path.posix.normalize(molde.replace('{caminho}', ref.replace(/\\/g, '/')));
}

function referencias(texto) {
  const rx = c.rxManifesto(String(c.campo('alcance.referencia')), 'g');
  const saida = [];
  for (const m of texto.matchAll(rx)) {
    if (m[1]) saida.push(m[1]);
  }
  return saida;
}

function alcance(raiz) {
  const marcas = [];
  const lidas = [];
  (c.campo('alcance.fontes', []) || []).forEach((f, i) => {
    const nivel = String(f.nivel || '');
    if (!nivel) c.falhar(`alcance.fontes[${i}] sem nivel`);
    if (Array.isArray(f.lista)) {
      for (const rel of f.lista) marcas.push({ arquivo: String(rel), nivel, origem: 'lista fixa' });
      return;
    }
    const rel = String(f.arquivo || '');
    const caminho = path.join(raiz, rel);
    let ok = rel !== '' && !rel.includes('..');
    if (ok) {
      try {
        const st = fs.lstatSync(caminho);
        ok = st.isFile() && !st.isSymbolicLink();
      } catch {
        ok = false;
      }
    }
    if (!ok) {
      lidas.push({ arquivo: rel, existe: false });
      return;
    }
    const texto = c.textoUtf8(fs.readFileSync(caminho));
    let refs;
    let origem;
    if (f.metodo) {
      const corpo = corpoDoMetodo(texto, String(f.metodo));
      origem = `${rel}::${f.metodo}`;
      refs = corpo === null ? [] : referencias(corpo);
    } else {
      origem = rel;
      refs = referencias(texto);
    }
    lidas.push({ arquivo: rel, metodo: f.metodo || null, existe: true, referencias: refs.length });
    for (const r of refs) marcas.push({ arquivo: arquivoDaClasse(r), nivel, origem });
  });
  return { contrato: c.CONTRATO, marcas, fontes_lidas: lidas };
}

module.exports = { alcance, corpoDoMetodo };

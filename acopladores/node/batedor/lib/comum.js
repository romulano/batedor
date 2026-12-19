'use strict';
/**
 * Utilidades comuns do contrato de acoplador v1 (lado JavaScript). Porte de
 * acopladores/php-base/batedor/lib/comum.php.
 *
 *   /alvo   código do alvo, SOMENTE LEITURA
 *   /saida  onde o comando grava o que produz
 *   saída padrão: um JSON (resumo do comando)
 *   código de saída: 0 ok · 2 uso errado · 3 não implementado · outro = falha
 */
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');

const CONTRATO = 1;
const SAIDA_NAO_IMPLEMENTADO = 3;

function raizAcoplador() {
  return process.env.BATEDOR_ACOPLADOR_RAIZ || '/batedor';
}

let manifestoCache = null;
function manifesto() {
  if (manifestoCache === null) {
    let bruto;
    try {
      bruto = fs.readFileSync(path.join(raizAcoplador(), 'manifesto.json'), 'utf8');
    } catch {
      falhar('manifesto.json ausente na imagem');
    }
    manifestoCache = JSON.parse(bruto);
  }
  return manifestoCache;
}

/** Lê um campo aninhado do manifesto: campo('fonte.caminhos', []). */
function campo(caminho, padrao = null) {
  let v = manifesto();
  for (const p of caminho.split('.')) {
    if (v === null || typeof v !== 'object' || !Object.prototype.hasOwnProperty.call(v, p)) {
      return padrao;
    }
    v = v[p];
  }
  return v;
}

function escrever(texto) {
  fs.writeSync(1, texto);
}

function responder(resumo, codigo = 0) {
  escrever(JSON.stringify(resumo, null, 2) + '\n');
  process.exit(codigo);
}

function falhar(msg, codigo = 1) {
  fs.writeSync(2, `erro: ${msg}\n`);
  escrever(JSON.stringify({ erro: msg }) + '\n');
  process.exit(codigo);
}

function naoImplementado(comando) {
  let nome = null;
  try {
    nome = campo('nome');
  } catch {
    nome = null;
  }
  escrever(JSON.stringify({ erro: 'nao_implementado', comando, acoplador: nome }) + '\n');
  process.exit(SAIDA_NAO_IMPLEMENTADO);
}

/** Grava atômico (tmp + rename) para o Batedor nunca ler arquivo pela metade. */
function gravar(arquivo, conteudo) {
  const tmp = arquivo + '.tmp';
  try {
    fs.writeFileSync(tmp, conteudo);
    fs.renameSync(tmp, arquivo);
  } catch (e) {
    falhar(`não consegui gravar ${arquivo}: ${e.message}`);
  }
}

function dirSaida() {
  const d = (process.env.BATEDOR_SAIDA || '/saida').replace(/\/+$/, '');
  try {
    fs.accessSync(d, fs.constants.W_OK);
    if (!fs.statSync(d).isDirectory()) throw new Error('não é pasta');
  } catch {
    falhar(`${d} não existe ou não é gravável`);
  }
  return d;
}

function dirAlvo() {
  const d = (process.env.BATEDOR_ALVO || '/alvo').replace(/\/+$/, '');
  try {
    if (!fs.statSync(d).isDirectory()) throw new Error('não é pasta');
  } catch {
    falhar(`${d} não existe`);
  }
  return d;
}

/** Regex do manifesto (dialeto comum a RE2/PCRE/JS) com a flag u. */
function rxManifesto(padrao, flags = '') {
  return new RegExp(padrao, 'u' + flags);
}

/** Ordem de caminhos por PARTES (igual ao sorted() de Path do Python e ao Batedor). */
function compararCaminhos(a, b) {
  const pa = a.split('/');
  const pb = b.split('/');
  const n = Math.min(pa.length, pb.length);
  for (let i = 0; i < n; i++) {
    if (pa[i] !== pb[i]) {
      return Buffer.compare(Buffer.from(pa[i]), Buffer.from(pb[i]));
    }
  }
  return pa.length - pb.length;
}

function ordenarCaminhos(lista) {
  return lista.sort(compararCaminhos);
}

/** Arquivos sob raiz/sub, recursivo, relativos à raiz. Não segue link simbólico. */
function listarArquivos(raiz, sub) {
  const base = path.join(raiz, sub.replace(/^\/+|\/+$/g, ''));
  const saida = [];
  let st;
  try {
    st = fs.lstatSync(base);
  } catch {
    return saida;
  }
  if (st.isFile()) {
    return [path.relative(raiz, base)];
  }
  if (!st.isDirectory()) {
    return saida;
  }
  const pilha = [base];
  while (pilha.length) {
    const d = pilha.pop();
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      const p = path.join(d, e.name);
      if (e.isSymbolicLink()) continue;
      if (e.isDirectory()) pilha.push(p);
      else if (e.isFile()) saida.push(path.relative(raiz, p));
    }
  }
  return ordenarCaminhos(saida);
}

/** Texto como UTF-8 com byte inválido trocado por U+FFFD (o TextDecoder já faz isso). */
function textoUtf8(bruto) {
  return new TextDecoder('utf-8', { fatal: false }).decode(bruto);
}

/** Caracteres (pontos de código), como o mb_strlen do PHP. */
function contarCaracteres(texto) {
  let n = texto.length;
  for (let i = 0; i < texto.length; i++) {
    const c = texto.charCodeAt(i);
    if (c >= 0xd800 && c <= 0xdbff && i + 1 < texto.length) {
      const d = texto.charCodeAt(i + 1);
      if (d >= 0xdc00 && d <= 0xdfff) {
        n--;
        i++;
      }
    }
  }
  return n;
}

function sha1(texto) {
  return crypto.createHash('sha1').update(texto, 'utf8').digest('hex');
}

module.exports = {
  CONTRATO, SAIDA_NAO_IMPLEMENTADO, raizAcoplador, manifesto, campo, responder, falhar, naoImplementado,
  gravar, dirSaida, dirAlvo, rxManifesto, ordenarCaminhos, compararCaminhos, listarArquivos, textoUtf8,
  contarCaracteres, sha1, escrever,
};

'use strict';
/**
 * Índice de símbolos e chamadas + esqueleto de arquivos JavaScript (contrato v1, §3.1 e §3.2), com
 * o @babel/parser (Flow, JSX e TypeScript). Um parse por arquivo alimenta os dois.
 *
 * Símbolos: classe (declaração ou `const X = class`); metodo "Classe::m" (métodos e campos de
 * classe com função, `X.prototype.m = function`, `X.m = function`); e as funções de nível de
 * MÓDULO — declaração, `const f = function/=>`, `exports.f = ...`, `module.exports = { f() {} }` —
 * como metodo "<arquivo sem extensão>::f"; a função-construtora X (que tem `X.prototype.m = ...`)
 * vira "X::constructor". O grafo do Batedor é de métodos ("Classe::m"); em
 * JavaScript, onde quase tudo é função de módulo, o módulo faz o papel da classe.
 * Chamadas: this.m() → variavel/this; this.x.m() → propriedade/x; obj.m() → variavel/obj;
 * super.m() → variavel/super; f() de função do próprio módulo → estatico "<módulo>::f";
 * f() de nome em `indice.sinks_de_funcao` → global (vira sink no grafo); outro f() (importado)
 * → variavel/{importado} (o grafo resolve pelo nome); o resto → expressao.
 */
const fs = require('node:fs');
const path = require('node:path');
const c = require('./comum');

const parser = require(path.join(c.raizAcoplador(), 'parser/node_modules/@babel/parser'));

const MAGICOS = new Set(['constructor', 'toString', 'toJSON', 'valueOf', 'then', 'inspect', '__proto__']);
const IGNORAR_CHAMADA = new Set(['require']);

function pluginsPara(rel) {
  if (/\.tsx?$/.test(rel)) {
    return ['typescript', ...(rel.endsWith('.tsx') ? ['jsx'] : []), 'decorators-legacy'];
  }
  return ['jsx', ['flow', { all: true }], 'decorators-legacy'];
}

const RX_AS = /(?<=[\w$)\]}])\s+as\s+(?=[A-Za-z_$?({[])/g;
/** Fim do tipo que começa em `i`: anda até `;` `,` ou fecho no nível 0 (ou fim de linha no nível 0), sem confundir `=>` com `>`. */
function fimDoTipo(t, i) {
  let prof = 0;
  for (; i < t.length; i++) {
    const ch = t[i];
    if (ch === '<' || ch === '(' || ch === '[' || ch === '{') prof++;
    else if (ch === '>' && t[i - 1] !== '=') {
      if (prof === 0) return i;
      prof--;
    } else if (ch === ')' || ch === ']' || ch === '}') {
      if (prof === 0) return i;
      prof--;
    } else if (prof === 0 && (ch === '\n' || ch === ';' || ch === ',' || ch === ':' || (ch === '=' && t[i + 1] !== '>') ||
               (ch === '?' && t[i + 1] === ' ') || (ch === '&' && t[i + 1] === '&') || (ch === '|' && t[i + 1] === '|'))) {
      return i;
    }
  }
  return i;
}
/** A posição `i` está dentro de string ('…', "…", `…` aberta na própria linha) ou de comentário de linha? */
function dentroDeString(t, i) {
  let q = null;
  for (let k = t.lastIndexOf('\n', i - 1) + 1; k < i; k++) {
    const ch = t[k];
    if (q) {
      if (ch === '\\') k++;
      else if (ch === q) q = null;
    } else if (ch === "'" || ch === '"' || ch === '`') {
      q = ch;
    } else if (ch === '/' && t[k + 1] === '/') {
      return true;
    }
  }
  return q !== null;
}
function linhaDeImport(t, i) {
  return /^\s*(?:import|export)\b/.test(t.slice(t.lastIndexOf('\n', i - 1) + 1, i + 1));
}
/** Troca t[a..b) por espaços, mantendo as quebras de linha (linha/coluna não mudam). */
function apagar(t, a, b, troca = '') {
  const meio = t.slice(a, b).replace(/[^\n]/g, ' ');
  return t.slice(0, a) + troca + meio.slice(troca.length) + t.slice(b);
}
// tipo de componente do Flow (`component(...props: any)`) em posição de tipo: vira `any`
const RX_COMPONENTE = /(?<=[:?|<,(]\s*)component\s*\(/g;
// anotação de tipo no catch: `catch (e: mixed)`
const RX_CATCH = /\bcatch\s*\(\s*[\w$]+\s*(:[^)]*)\)/g;
/**
 * Sintaxe do Flow novo que o @babel/parser não conhece (casts `x as T`, tipos `component(...)`,
 * anotação no catch): apagada com espaços, sem mexer em linha/coluna. Só na última tentativa, e
 * nunca em linha de import/export (onde `as` renomeia).
 */
function semCastsFlow(texto) {
  let t = texto;
  for (const m of [...texto.matchAll(RX_AS)].reverse()) {
    if (linhaDeImport(t, m.index) || dentroDeString(t, m.index)) continue;
    t = apagar(t, m.index, fimDoTipo(t, m.index + m[0].length));
  }
  for (const m of [...t.matchAll(RX_COMPONENTE)].reverse()) {
    if (dentroDeString(t, m.index)) continue;
    let prof = 1;
    let fim = m.index + m[0].length;
    for (; fim < t.length && prof > 0; fim++) {
      if (t[fim] === '(') prof++;
      else if (t[fim] === ')') prof--;
    }
    if (prof === 0) t = apagar(t, m.index, fim, 'any');
  }
  for (const m of [...t.matchAll(RX_CATCH)].reverse()) {
    const a = m.index + m[0].length - 1 - m[1].length;
    t = apagar(t, a, a + m[1].length);
  }
  return t;
}

function analisar(texto, rel) {
  const base = {
    sourceType: 'unambiguous', allowReturnOutsideFunction: true, allowImportExportEverywhere: true,
    allowAwaitOutsideFunction: true, allowSuperOutsideMethod: true, allowUndeclaredExports: true,
    allowNewTargetOutsideFunction: true, errorRecovery: true,
  };
  // Flow e TypeScript não convivem num parse: tenta o do arquivo, depois os outros.
  const tentativas = /\.tsx?$/.test(rel)
    ? [pluginsPara(rel)]
    : [pluginsPara(rel), ['jsx', 'typescript', 'decorators-legacy'], ['jsx']];
  let erro;
  for (const plugins of tentativas) {
    try {
      return parser.parse(texto, { ...base, plugins });
    } catch (e) {
      erro = erro || e;
    }
  }
  if (!/\.tsx?$/.test(rel) && /\bas\s/.test(texto)) {
    try {
      return parser.parse(semCastsFlow(texto), { ...base, plugins: pluginsPara(rel) });
    } catch {
      // fica o primeiro erro
    }
  }
  throw erro;
}

function nomeDaChave(no) {
  if (!no) return null;
  switch (no.type) {
    case 'Identifier': return no.name;
    case 'PrivateName': return '#' + no.id.name;
    case 'StringLiteral': return no.value;
    case 'NumericLiteral': return String(no.value);
    default: return null;
  }
}

function ehFuncao(no) {
  return !!no && (no.type === 'FunctionExpression' || no.type === 'ArrowFunctionExpression');
}

/** Texto curto de uma expressão de nome (A, A.B, A.B.C) ou null. */
function nomeDeMembro(no) {
  if (!no) return null;
  if (no.type === 'Identifier') return no.name;
  if (no.type === 'ThisExpression') return 'this';
  if (no.type === 'MemberExpression' && !no.computed) {
    const o = nomeDeMembro(no.object);
    const p = nomeDaChave(no.property);
    return o && p ? o + '.' + p : null;
  }
  return null;
}

function parametros(fn, texto) {
  if (!fn || !fn.params) return '';
  const ps = fn.params.map((p) => texto.slice(p.start, p.end).replace(/\s+/g, ' '));
  const s = ps.join(', ').trim();
  return Array.from(s).slice(0, 110).join('');
}

function privado(nome) {
  return nome.startsWith('#') || nome.startsWith('_');
}

/** Funções-construtoras: X com `X.prototype.m = ...`, `X.prototype = ...` ou `ObjectSetPrototypeOf(X.prototype, ...)`. */
function construtoresDoModulo(programa) {
  const nomes = new Set();
  const protoDe = (no) => {
    if (!no || no.type !== 'MemberExpression' || no.computed) return null;
    if (nomeDaChave(no.property) === 'prototype' && no.object.type === 'Identifier') return no.object.name;
    return protoDe(no.object);
  };
  for (const st of programa.body) {
    if (st.type !== 'ExpressionStatement') continue;
    const e = st.expression;
    if (e.type === 'AssignmentExpression') {
      const x = protoDe(e.left);
      if (x) nomes.add(x);
    } else if (e.type === 'CallExpression' && ['ObjectSetPrototypeOf', 'Object.setPrototypeOf'].includes(nomeDeMembro(e.callee))) {
      const x = protoDe(e.arguments[0]);
      if (x) nomes.add(x);
    }
  }
  return nomes;
}

/** Nomes de função declarados no nível do módulo (para resolver `f()` no próprio arquivo). */
function funcoesDoModulo(programa) {
  const nomes = new Set();
  for (const st of programa.body) {
    const d = st.type === 'ExportNamedDeclaration' || st.type === 'ExportDefaultDeclaration' ? st.declaration : st;
    if (!d) continue;
    if (d.type === 'FunctionDeclaration' && d.id) nomes.add(d.id.name);
    if (d.type === 'VariableDeclaration') {
      for (const v of d.declarations) {
        if (v.id && v.id.type === 'Identifier' && ehFuncao(v.init)) nomes.add(v.id.name);
      }
    }
  }
  return nomes;
}

class Visitante {
  constructor(rel, texto, programa, sinks) {
    this.rel = rel;
    this.texto = texto;
    this.modulo = rel.replace(/\.[^./]+$/, '');
    this.locais = funcoesDoModulo(programa);
    this.construtores = construtoresDoModulo(programa);
    this.sinks = sinks;
    this.simbolos = [];
    this.chamadas = [];
    this.classes = [];
    this.metodos = [];
    this.foreach = 0;
    this.escopo = ['{arquivo}'];
    this.classe = [];
  }

  simbolo(tipo, fqn, no, vis = null, est = 0, mag = 0) {
    if (!fqn) return;
    this.simbolos.push({ tipo, fqn, arquivo: this.rel, linha: no.loc.start.line, linha_fim: no.loc.end.line,
      visibilidade: vis, estatico: est, magico: mag });
  }

  publico(nome, fn, est) {
    if (!nome || privado(nome)) return;
    this.metodos.push((est ? 'static ' : '') + nome + '(' + parametros(fn, this.texto) + ')');
  }

  aresta(nome, sobre, prop, no) {
    this.chamadas.push({ de_fqn: this.escopo[this.escopo.length - 1], nome_chamado: nome, sobre,
      propriedade: prop, arquivo: this.rel, linha: no.loc.start.line });
  }

  dentro(fqn, fn) {
    this.escopo.push(fqn);
    try {
      fn();
    } finally {
      this.escopo.pop();
    }
  }

  classeDe(no, nome) {
    const fqn = nome || '{anonima}';
    const ext = no.superClass ? nomeDeMembro(no.superClass) : null;
    this.classes.push({ tipo: 'class', fqn, extends: ext ? [ext] : [], implements: [], abstrata: false });
    this.simbolo('classe', fqn, no);
    this.classe.push(fqn);
    try {
      this.dentro(fqn, () => {
        for (const m of no.body.body) {
          const nomeM = nomeDaChave(m.key);
          const est = m.static ? 1 : 0;
          if (m.type === 'ClassMethod' || m.type === 'ClassPrivateMethod' || m.type === 'TSDeclareMethod') {
            const n = nomeM || '{dinamico}';
            const vis = m.type === 'ClassPrivateMethod' || n.startsWith('#') ? 'private' : (n.startsWith('_') ? 'protected' : 'public');
            const mfqn = fqn + '::' + n;
            this.simbolo('metodo', mfqn, m, vis, est, MAGICOS.has(n) ? 1 : 0);
            if (vis === 'public' && m.kind !== 'constructor') this.publico(n, m, est);
            this.dentro(mfqn, () => this.visitar(m.body));
          } else if ((m.type === 'ClassProperty' || m.type === 'ClassPrivateProperty') && ehFuncao(m.value)) {
            const n = nomeM || '{dinamico}';
            const vis = m.type === 'ClassPrivateProperty' || n.startsWith('#') ? 'private' : 'public';
            const mfqn = fqn + '::' + n;
            this.simbolo('metodo', mfqn, m, vis, est, 0);
            if (vis === 'public') this.publico(n, m.value, est);
            this.dentro(mfqn, () => this.visitar(m.value.body));
          } else {
            this.visitar(m);
          }
        }
      });
    } finally {
      this.classe.pop();
    }
  }

  funcao(nome, fn, no, vis = null, est = 0, tipo = 'funcao') {
    let fqn = nome;
    if (tipo === 'funcao') {
      // função de módulo: "<arquivo>::f"; aninhada, fica no escopo de quem a contém
      if (this.escopo.length > 1) {
        this.visitar(fn.body);
        return;
      }
      fqn = this.modulo + '::' + nome;
      vis = 'public';
      if (this.construtores.has(nome)) {
        // função-construtora: o corpo é o construtor da "classe" dos métodos de protótipo, para
        // que this.m() dentro dela resolva em X::m
        fqn = nome + '::constructor';
        this.simbolo('metodo', fqn, no, 'public', 0, 1);
        this.publico(nome, fn, 0);
        this.dentro(fqn, () => this.visitar(fn.body));
        return;
      }
    }
    this.simbolo('metodo', fqn, no, vis || 'public', est, 0);
    const curto = fqn.split('::').pop();
    if (this.escopo.length === 1 || tipo === 'metodo') this.publico(curto, fn, est);
    this.dentro(fqn, () => this.visitar(fn.body));
  }

  /** `alvo = function` em atribuição: protótipo, estático, exports. */
  atribuicao(esq, dir, no) {
    if (esq.type !== 'MemberExpression' || esq.computed) return false;
    const prop = nomeDaChave(esq.property);
    if (!prop) return false;
    const obj = esq.object;
    if (ehFuncao(dir) || dir.type === 'ClassExpression') {
      // X.prototype.m = function
      if (obj.type === 'MemberExpression' && !obj.computed && nomeDaChave(obj.property) === 'prototype') {
        const cls = nomeDeMembro(obj.object);
        if (cls && dir.type !== 'ClassExpression') {
          this.funcao(cls + '::' + prop, dir, no, privado(prop) ? 'protected' : 'public', 0, 'metodo');
          return true;
        }
      }
      const dono = nomeDeMembro(obj);
      if (dono === 'exports' || dono === 'module.exports') {
        if (dir.type === 'ClassExpression') this.classeDe(dir, prop);
        else this.funcao(prop, dir, no);
        return true;
      }
      if (dono && dono !== 'this' && dir.type !== 'ClassExpression') {
        // X.m = function: estático se X tem cara de construtora (Maiúscula); senão é método de um
        // objeto-protótipo (app.handle, res.send no Express)
        this.funcao(dono + '::' + prop, dir, no, privado(prop) ? 'protected' : 'public', /^[A-Z]/.test(dono) ? 1 : 0, 'metodo');
        return true;
      }
    }
    return false;
  }

  objetoExportado(obj) {
    for (const p of obj.properties) {
      const n = nomeDaChave(p.key);
      if (!n) {
        this.visitar(p);
        continue;
      }
      if (p.type === 'ObjectMethod') this.funcao(n, p, p);
      else if (p.type === 'ObjectProperty' && ehFuncao(p.value)) this.funcao(n, p.value, p);
      else this.visitar(p);
    }
  }

  chamada(no) {
    const cal = no.callee;
    if (cal.type === 'Identifier') {
      const n = cal.name;
      if (IGNORAR_CHAMADA.has(n)) return;
      if (this.locais.has(n)) this.aresta(this.construtores.has(n) ? n + '::constructor' : this.modulo + '::' + n, 'estatico', null, no);
      else if (this.sinks.has(n.toLowerCase())) this.aresta(n, 'global', null, no);
      else this.aresta(n, 'variavel', '{importado}', no);
    } else if (cal.type === 'MemberExpression' || cal.type === 'OptionalMemberExpression') {
      const nome = cal.computed ? (cal.property.type === 'StringLiteral' ? cal.property.value : '{dinamico}') : nomeDaChave(cal.property);
      const o = cal.object;
      if (nome === 'forEach') this.foreach++;
      if (o.type === 'ThisExpression') this.aresta(nome, 'variavel', 'this', no);
      else if (o.type === 'Super') this.aresta(nome, 'variavel', 'super', no);
      else if ((o.type === 'MemberExpression' || o.type === 'OptionalMemberExpression') && o.object.type === 'ThisExpression' && !o.computed) {
        this.aresta(nome, 'propriedade', nomeDaChave(o.property) || '{dinamico}', no);
      } else if (o.type === 'Identifier') this.aresta(nome, 'variavel', o.name, no);
      else this.aresta(nome, 'expressao', null, no);
    }
  }

  visitar(no) {
    if (!no || typeof no.type !== 'string') return;
    switch (no.type) {
      case 'ClassDeclaration':
        this.classeDe(no, no.id ? no.id.name : null);
        return;
      case 'FunctionDeclaration':
        if (no.id) {
          this.funcao(no.id.name, no, no);
          return;
        }
        break;
      case 'VariableDeclarator':
        if (no.id && no.id.type === 'Identifier' && no.init) {
          if (ehFuncao(no.init)) {
            this.funcao(no.id.name, no.init, no);
            return;
          }
          if (no.init.type === 'ClassExpression') {
            this.classeDe(no.init, no.init.id ? no.init.id.name : no.id.name);
            return;
          }
        }
        break;
      case 'AssignmentExpression':
        if (this.atribuicao(no.left, no.right, no)) return;
        if (no.right && ['module.exports', 'exports'].includes(nomeDeMembro(no.left))) {
          let obj = no.right;
          // module.exports = ObjectFreeze({...}) / Object.freeze({...})
          if (obj.type === 'CallExpression' && ['ObjectFreeze', 'Object.freeze'].includes(nomeDeMembro(obj.callee)) &&
              obj.arguments[0] && obj.arguments[0].type === 'ObjectExpression') {
            obj = obj.arguments[0];
          }
          if (obj.type === 'ObjectExpression') {
            this.objetoExportado(obj);
            return;
          }
        }
        if (no.right && ehFuncao(no.right) && nomeDeMembro(no.left) === 'module.exports') {
          this.funcao(no.right.id ? no.right.id.name : path.basename(this.rel).replace(/\.[^.]+$/, ''), no.right, no);
          return;
        }
        break;
      case 'ForOfStatement':
      case 'ForInStatement':
        this.foreach++;
        break;
      case 'CallExpression':
      case 'OptionalCallExpression':
        this.chamada(no);
        break;
      default:
        break;
    }
    for (const k of Object.keys(no)) {
      if (k === 'loc' || k === 'leadingComments' || k === 'trailingComments' || k === 'innerComments' || k === 'extra') continue;
      const v = no[k];
      if (Array.isArray(v)) {
        for (const x of v) if (x && typeof x.type === 'string') this.visitar(x);
      } else if (v && typeof v.type === 'string') {
        this.visitar(v);
      }
    }
  }
}

let regras = null;
function regrasDoAlvo() {
  if (regras) return regras;
  const sinais = Object.entries(c.campo('mapa.sinais', {}) || {})
    .map(([n, p]) => [n, c.rxManifesto(p)])
    .sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
  const sinks = (c.campo('mapa.sinks', []) || []).map((s) => [c.rxManifesto(s.regex), s.impacto]);
  regras = { sinais, sinks };
  return regras;
}

function fichaDe(texto, bruto, v) {
  const r = regrasDoAlvo();
  const sinais = r.sinais.filter(([, rx]) => rx.test(texto)).map(([n]) => n);
  const sinks = [...new Set(r.sinks.filter(([rx]) => rx.test(texto)).map(([, i]) => i))].sort();
  return {
    namespace: '',
    classes: v ? v.classes : [],
    traits: [],
    metodos_publicos: v ? v.metodos : [],
    sinais,
    sinks,
    foreach: v ? v.foreach : 0,
    so_contrato: false,
    bytes: c.contarCaracteres(texto),
    sha: c.sha1(texto),
    tamanho: bruto.length,
  };
}

/**
 * Indexa raiz: grava indice.jsonl e esqueleto.json em saida e devolve o resumo.
 * Esqueleto: TODO arquivo de `fonte.caminhos` com extensão de `fonte.extensoes`; índice: os mesmos
 * menos os de `indice.ignorar` (substring de "/" + caminho) e os maiores que `indice.max_bytes`.
 */
function indexar(raiz, saida) {
  const extensoes = (c.campo('fonte.extensoes', ['.js']) || []).map(String);
  const ignorar = (c.campo('indice.ignorar', []) || []).map(String).filter(Boolean);
  const maxBytes = Number(c.campo('indice.max_bytes', 2000000));
  const sinks = new Set((c.campo('indice.sinks_de_funcao', []) || []).map((x) => String(x).toLowerCase()));
  const todos = new Set();
  for (const sub of c.campo('fonte.caminhos', []) || []) {
    for (const rel of c.listarArquivos(raiz, String(sub))) todos.add(rel);
  }
  const arquivos = c.ordenarCaminhos([...todos]).filter((rel) => extensoes.some((e) => rel.endsWith(e)));
  const tmp = path.join(saida, 'indice.jsonl.tmp');
  const fd = fs.openSync(tmp, 'w');
  const emitir = (r) => fs.writeSync(fd, JSON.stringify(r) + '\n');
  const esq = {};
  const n = { arquivos: 0, linhas: 0, simbolos: 0, chamadas: 0, erros: 0 };
  for (const rel of arquivos) {
    let bruto;
    try {
      bruto = fs.readFileSync(path.join(raiz, rel));
    } catch {
      n.erros++;
      emitir({ t: 'erro', arquivo: rel, erro: 'ilegivel' });
      continue;
    }
    const texto = c.textoUtf8(bruto);
    const ignorado = ignorar.some((ig) => ('/' + rel).includes(ig));
    const grande = bruto.length > maxBytes;
    let v = null;
    let erro = null;
    try {
      const ast = analisar(texto, rel);
      v = new Visitante(rel, texto, ast.program, sinks);
      v.visitar(ast.program);
    } catch (e) {
      erro = String(e.message || e).slice(0, 160);
      v = null;
    }
    esq[rel] = fichaDe(texto, bruto, v);
    if (ignorado) continue;
    if (grande) {
      n.erros++;
      emitir({ t: 'erro', arquivo: rel, erro: 'grande demais' });
      continue;
    }
    n.arquivos++;
    n.linhas += texto.split('\n').length;
    if (erro !== null) {
      n.erros++;
      emitir({ t: 'erro', arquivo: rel, erro });
      continue;
    }
    for (const s of v.simbolos) {
      emitir({ t: 'simbolo', ...s });
      n.simbolos++;
    }
    for (const ch of v.chamadas) {
      if (!ch.de_fqn || !ch.nome_chamado) continue;
      emitir({ t: 'chamada', ...ch });
      n.chamadas++;
    }
  }
  emitir({ t: 'resumo', ...n });
  fs.closeSync(fd);
  fs.renameSync(tmp, path.join(saida, 'indice.jsonl'));
  c.gravar(path.join(saida, 'esqueleto.json'), JSON.stringify({ contrato: c.CONTRATO, arquivos: esq }));
  return { ...n, no_esqueleto: Object.keys(esq).length };
}

module.exports = { indexar, analisar };

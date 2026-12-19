'use strict';
/**
 * Lab do contrato v1 para alvos JavaScript. O modo vem de `lab.modo` no manifesto:
 *
 *   binario_node  o alvo é o próprio Node.js: o lab é o BINÁRIO OFICIAL da versão da tag
 *                 (nodejs.org/dist, conferido pelo SHASUMS256), em /app/bin/node;
 *   projeto_npm   o alvo é um pacote npm cujo repositório se instala sozinho (ex.: Express): o
 *                 código da tag vai para /app e as dependências de produção para /app/node_modules;
 *   pacotes_npm   o alvo é um monorepo que só existe montado no registro (ex.: React): os pacotes
 *                 de `lab.pacotes_da_tag` são instalados do registro, na versão da tag.
 *
 * Montagens:
 *   preparar-lab         /alvo (tag inteira, só leitura) → /saida/app             [com rede]
 *   preparar-lab extra   /app (só leitura) → /saida/node_modules dos pacotes pedidos [com rede]
 *   executar ARQ         /app (só leitura), /poc (gravável), /lab (opcional)      [sem rede]
 *   servidor ARQ         idem, servidor HTTP em 0.0.0.0:<porta_http>             [rede interna]
 */
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const { spawnSync, spawn } = require('node:child_process');
const c = require('./comum');

const DIR_APP = '/app';
const DIR_POC = '/poc';
const DIR_LAB = '/lab';

function modo() {
  const m = String(c.campo('lab.modo', 'projeto_npm'));
  if (!['binario_node', 'projeto_npm', 'pacotes_npm'].includes(m)) c.falhar(`lab.modo desconhecido: ${m}`, 2);
  return m;
}

/** Roda um comando (sem shell) e devolve {codigo, saida}. */
function rodar(args, { cwd, env, tempo = 0 } = {}) {
  const cmd = tempo > 0 ? ['timeout', '-k', '5', String(tempo), ...args] : args;
  const r = spawnSync(cmd[0], cmd.slice(1), { cwd, env: env || process.env, encoding: 'utf8', maxBuffer: 64 << 20,
    stdio: ['ignore', 'pipe', 'pipe'] });
  if (r.error) return { codigo: 127, saida: `não consegui iniciar ${cmd[0]}: ${r.error.message}` };
  const codigo = r.status === null ? 128 + (require('node:os').constants.signals[r.signal] || 0) : r.status;
  return { codigo, saida: (r.stdout || '') + (r.stderr || '') };
}

function fimTexto(s, n = 1500) {
  return s.length > n ? s.slice(-n) : s;
}

/** Ambiente do npm: tudo em /tmp (raiz somente leitura), sem auditoria, sem scripts. */
function envNpm(extra = {}) {
  fs.mkdirSync('/tmp/home', { recursive: true });
  return {
    PATH: process.env.PATH || '/usr/local/bin:/usr/bin:/bin',
    HOME: '/tmp/home',
    npm_config_cache: '/tmp/npm-cache',
    npm_config_userconfig: '/tmp/npmrc-inexistente',
    npm_config_update_notifier: 'false',
    npm_config_fund: 'false',
    npm_config_audit: 'false',
    npm_config_ignore_scripts: 'true',
    npm_config_loglevel: 'error',
    npm_config_user_agent: 'batedor',
    ...extra,
  };
}

function apagarArvore(d) {
  fs.rmSync(d, { recursive: true, force: true });
}

/** Copia uma árvore sem seguir (nem copiar) link simbólico. */
function copiarArvore(de, para) {
  let n = 0;
  fs.mkdirSync(para, { recursive: true, mode: 0o750 });
  for (const e of fs.readdirSync(de, { withFileTypes: true })) {
    const a = path.join(de, e.name);
    const b = path.join(para, e.name);
    if (e.isSymbolicLink()) continue;
    if (e.isDirectory()) n += copiarArvore(a, b);
    else if (e.isFile()) {
      fs.copyFileSync(a, b);
      n++;
    }
  }
  return n;
}

function lerJSON(arq) {
  try {
    return JSON.parse(fs.readFileSync(arq, 'utf8'));
  } catch {
    return null;
  }
}

/** Pacotes de um node_modules (nome → versão), inclusive escopados e aninhados de 1º nível. */
function pacotesDe(nm, out = {}) {
  let ents;
  try {
    ents = fs.readdirSync(nm, { withFileTypes: true });
  } catch {
    return out;
  }
  for (const e of ents) {
    if (!e.isDirectory() || e.name.startsWith('.')) continue;
    if (e.name.startsWith('@')) {
      for (const s of fs.readdirSync(path.join(nm, e.name), { withFileTypes: true })) {
        if (!s.isDirectory()) continue;
        const pj = lerJSON(path.join(nm, e.name, s.name, 'package.json'));
        if (pj && pj.name && !out[pj.name]) out[pj.name] = String(pj.version || '');
      }
      continue;
    }
    const pj = lerJSON(path.join(nm, e.name, 'package.json'));
    if (pj && pj.name && !out[pj.name]) out[pj.name] = String(pj.version || '');
  }
  return out;
}

function ordenado(o) {
  return Object.fromEntries(Object.entries(o).sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)));
}

/** O que o lab da tag já traz (nome → versão). */
function instalados(app, versao) {
  const m = modo();
  if (m === 'binario_node') return { node: versao };
  const out = pacotesDe(path.join(app, 'node_modules'));
  if (m === 'projeto_npm') {
    const raiz = lerJSON(path.join(app, 'package.json'));
    if (raiz && raiz.name) out[raiz.name] = versao;
  }
  return ordenado(out);
}

function versaoDaTag() {
  const v = String(process.env.BATEDOR_VERSAO || '');
  if (!/^[0-9][0-9A-Za-z.+-]{0,40}$/.test(v)) c.falhar('BATEDOR_VERSAO ausente ou inválida', 2);
  return v;
}

function arquivoPoc(nome) {
  nome = String(nome || '');
  if (!/^[A-Za-z0-9][A-Za-z0-9_.-]{0,80}$/.test(nome) || nome.includes('..')) {
    c.falhar('arquivo do PoC inválido (use um nome simples dentro de /poc)', 2);
  }
  const arq = path.join(DIR_POC, nome);
  if (!fs.existsSync(arq)) c.falhar(`${arq} não existe`, 2);
  return arq;
}

/** Binário que roda o PoC: o do alvo (binario_node) ou o da imagem. */
function binarioDoPoC(app = DIR_APP) {
  return modo() === 'binario_node' ? path.join(app, 'bin', 'node') : process.execPath;
}

/** Ambiente limpo do PoC: nada herdado do container além do mínimo e das variáveis do lab. */
function envDoPoC(app = DIR_APP) {
  const env = { PATH: '/usr/local/bin:/usr/bin:/bin', HOME: '/tmp', TMPDIR: '/tmp', LANG: 'C.UTF-8' };
  if (modo() !== 'binario_node') env.NODE_PATH = `${app}/node_modules:${DIR_LAB}/node_modules`;
  for (const [k, v] of Object.entries(process.env)) {
    if (k.startsWith('LAB_') || k === 'BATEDOR_TEMPO') env[k] = v;
  }
  return env;
}

/** Portão de plataforma: o lab carrega NESTE ambiente? (o PoC não pode descobrir isso). */
function conferirCarga(app) {
  const m = modo();
  let script;
  if (m === 'binario_node') {
    script = "console.log('AUTOLOAD_OK node ' + process.versions.node + ' ' + process.platform + '/' + process.arch)";
  } else if (m === 'projeto_npm') {
    script = `const x = require(${JSON.stringify(app)}); console.log('AUTOLOAD_OK ' + typeof x + ' node ' + process.versions.node)`;
  } else {
    const ps = (c.campo('lab.carregar', []) || []).map(String);
    script = ps.map((p) => `require(${JSON.stringify(p)});`).join('') + "console.log('AUTOLOAD_OK node ' + process.versions.node)";
  }
  const env = envDoPoC(app);
  const r = rodar([binarioDoPoC(app), '-e', script], { cwd: '/tmp', env, tempo: 120 });
  return [r.codigo === 0 && r.saida.includes('AUTOLOAD_OK'), fimTexto(r.saida.trim(), 700)];
}

async function baixar(url, destino) {
  const resp = await fetch(url, { headers: { 'User-Agent': 'batedor' } });
  if (!resp.ok) throw new Error(`HTTP ${resp.status} em ${url}`);
  const h = crypto.createHash('sha256');
  const fd = fs.openSync(destino, 'w');
  for await (const pedaco of resp.body) {
    h.update(pedaco);
    fs.writeSync(fd, pedaco);
  }
  fs.closeSync(fd);
  return h.digest('hex');
}

const ARQ_NODE = { x64: 'linux-x64', arm64: 'linux-arm64' };

async function prepararBinarioNode(saida, versao, tempo) {
  const arq = ARQ_NODE[process.arch];
  if (!arq) c.falhar(`arquitetura sem binário oficial: ${process.arch}`);
  const base = `https://nodejs.org/dist/v${versao}/`;
  const nome = `node-v${versao}-${arq}.tar.xz`;
  const t = setTimeout(() => c.falhar(`preparo passou de ${tempo} s`), tempo * 1000);
  try {
    const sums = await fetch(base + 'SHASUMS256.txt', { headers: { 'User-Agent': 'batedor' } });
    if (!sums.ok) return { estado: 'falhou', onde: 'SHASUMS256.txt', saida: `HTTP ${sums.status} em ${base}` };
    const linha = (await sums.text()).split('\n').find((l) => l.trim().endsWith('  ' + nome));
    if (!linha) return { estado: 'falhou', onde: 'SHASUMS256.txt', saida: `${nome} não está na lista` };
    const esperado = linha.trim().split(/\s+/)[0];
    const pacote = path.join(saida, nome);
    const got = await baixar(base + nome, pacote);
    if (got !== esperado) return { estado: 'falhou', onde: 'sha256', saida: `${nome}: ${got}, esperado ${esperado}` };
    const novo = path.join(saida, 'app.novo');
    apagarArvore(novo);
    fs.mkdirSync(novo, { recursive: true });
    const r = rodar(['tar', '-xJf', pacote, '-C', novo, '--strip-components=1', '--no-same-owner', '--no-same-permissions'], { tempo: 600 });
    fs.rmSync(pacote, { force: true });
    if (r.codigo !== 0) return { estado: 'falhou', onde: 'tar', saida: fimTexto(r.saida, 900) };
    // Só o binário interessa ao PoC: cabeçalhos, npm e corepack ficam de fora.
    for (const x of ['include', 'share', 'lib', 'CHANGELOG.md', 'README.md']) apagarArvore(path.join(novo, x));
    for (const x of fs.readdirSync(path.join(novo, 'bin'))) {
      if (x !== 'node') fs.rmSync(path.join(novo, 'bin', x), { force: true });
    }
    const app = path.join(saida, 'app');
    apagarArvore(app);
    fs.renameSync(novo, app);
    return { estado: 'pronto', sha256: got, origem: base + nome };
  } finally {
    clearTimeout(t);
  }
}

function prepararProjetoNpm(alvo, saida, versao, tempo) {
  if (!fs.existsSync(path.join(alvo, 'package.json'))) c.falhar('o código da tag não tem package.json');
  const app = path.join(saida, 'app');
  apagarArvore(app);
  const n = copiarArvore(alvo, app);
  // O lock do repositório (se houver) é respeitado; sem lock, o npm resolve as faixas do package.json HOJE.
  const temLock = fs.existsSync(path.join(app, 'package-lock.json'));
  const r = rodar(['npm', temLock ? 'ci' : 'install', '--omit=dev', '--ignore-scripts', '--no-audit', '--no-fund',
    ...(temLock ? [] : ['--no-package-lock'])], { cwd: app, env: envNpm(), tempo });
  apagarArvore('/tmp/npm-cache');
  if (r.codigo !== 0) return { estado: 'falhou', onde: 'npm install', saida: fimTexto(r.saida, 900) };
  return { estado: 'pronto', arquivos_da_tag: n, lock_do_repositorio: temLock };
}

function prepararPacotesNpm(saida, versao, tempo) {
  const nomes = (c.campo('lab.pacotes_da_tag', []) || []).map(String);
  if (nomes.length === 0) c.falhar('lab.pacotes_da_tag vazio');
  const app = path.join(saida, 'app');
  apagarArvore(app);
  fs.mkdirSync(app, { recursive: true });
  const deps = Object.fromEntries(nomes.map((p) => [p, versao]));
  c.gravar(path.join(app, 'package.json'), JSON.stringify({ name: 'batedor-lab', private: true, dependencies: deps }, null, 2));
  const r = rodar(['npm', 'install', '--omit=dev', '--ignore-scripts', '--legacy-peer-deps', '--no-audit', '--no-fund'],
    { cwd: app, env: envNpm(), tempo });
  apagarArvore('/tmp/npm-cache');
  if (r.codigo !== 0) return { estado: 'falhou', onde: 'npm install dos pacotes da tag', saida: fimTexto(r.saida, 900) };
  return { estado: 'pronto', pacotes_da_tag: deps };
}

/** preparar-lab extra: pacotes pedidos pelo lab sob medida, num node_modules à parte. */
function prepararExtra(saida, versao, tempo) {
  if (!fs.existsSync(DIR_APP)) c.falhar('lab da tag ausente em /app');
  let pacotes;
  try {
    pacotes = JSON.parse(String(process.env.BATEDOR_PACOTES || ''));
  } catch {
    pacotes = null;
  }
  if (!pacotes || typeof pacotes !== 'object' || Array.isArray(pacotes) || Object.keys(pacotes).length === 0) {
    c.falhar('BATEDOR_PACOTES vazio ou inválido', 2);
  }
  const rxNome = new RegExp(String(c.campo('lab.pacotes.nome', '^$')));
  const rxVersao = new RegExp(String(c.campo('lab.pacotes.versao', '^$')));
  const rxIntocavel = new RegExp(String(c.campo('lab.pacotes.intocaveis', '^$')));
  const max = Number(c.campo('lab.pacotes.max', 0));
  if (Object.keys(pacotes).length > max) c.falhar(`mais de ${max} pacotes`, 2);
  const ja = instalados(DIR_APP, versao);
  for (const [n, v] of Object.entries(pacotes)) {
    if (typeof v !== 'string' || !rxNome.test(n) || !rxVersao.test(v) || rxIntocavel.test(n) || ja[n] !== undefined) {
      c.falhar(`pacote recusado: ${n}`, 2);
    }
  }
  c.gravar(path.join(saida, 'package.json'), JSON.stringify({ name: 'batedor-lab-sob-medida', private: true, dependencies: pacotes }, null, 2));
  const r = rodar(['npm', 'install', '--omit=dev', '--ignore-scripts', '--legacy-peer-deps', '--no-audit', '--no-fund'],
    { cwd: saida, env: envNpm(), tempo });
  apagarArvore('/tmp/npm-cache');
  if (r.codigo !== 0) return { estado: 'falhou', onde: 'npm install dos pacotes pedidos', saida: fimTexto(r.saida, 900) };
  return { estado: 'pronto', pacotes, lock: fs.existsSync(path.join(saida, 'package-lock.json')) };
}

/** Rótulo do runtime: o MESMO texto no preparar-lab e no --conferir (o Batedor compara os dois). */
function rotuloRuntime(v) {
  return `Node.js ${v}`;
}

/** Versão do alvo no lab e de onde ela veio (manifesto lab.conferir é só o rótulo). */
function conferirVersao() {
  const m = modo();
  const r = { runtime: rotuloRuntime(process.versions.node), extensoes: [] };
  if (m === 'binario_node') {
    const bin = path.join(DIR_APP, 'bin', 'node');
    const x = rodar([bin, '-p', 'process.versions.node'], { cwd: '/tmp', env: envDoPoC(), tempo: 60 });
    if (x.codigo !== 0) c.falhar('o node do lab não roda: ' + fimTexto(x.saida, 400));
    r.versao = x.saida.trim();
    r.de = bin;
    r.runtime = rotuloRuntime(r.versao); // o runtime do PoC é o binário da tag, não o da imagem
  } else if (m === 'projeto_npm') {
    const pj = lerJSON(path.join(DIR_APP, 'package.json'));
    if (pj) {
      r.versao = String(pj.version || '');
      r.de = path.join(DIR_APP, 'package.json');
    }
  } else {
    const p = String(c.campo('lab.pacote_versao', (c.campo('lab.pacotes_da_tag', []) || [])[0] || ''));
    const arq = path.join(DIR_APP, 'node_modules', p, 'package.json');
    const pj = lerJSON(arq);
    if (pj) {
      r.versao = String(pj.version || '');
      r.de = arq;
    }
  }
  return r;
}

/** Roda o PoC com o código de saída dele (124 = estourou o tempo), saída direto no container. */
function executarPoC(arq) {
  const tempo = Math.max(1, Math.min(3600, Number(process.env.BATEDOR_TEMPO || 120)));
  return new Promise((resolve) => {
    const p = spawn('timeout', ['-k', '5', String(tempo), binarioDoPoC(), arq],
      { cwd: DIR_POC, env: envDoPoC(), stdio: ['ignore', 'inherit', 'inherit'] });
    p.on('error', () => c.falhar('não consegui iniciar o node do PoC'));
    p.on('exit', (codigo, sinal) => resolve(codigo === null ? 128 + (require('node:os').constants.signals[sinal] || 0) : codigo));
  });
}

function servidor(arq) {
  const porta = Number(c.campo('lab.porta_http', 8000));
  const env = { ...envDoPoC(), PORT: String(porta), HOST: '0.0.0.0', BATEDOR_WORKERS: String(process.env.BATEDOR_WORKERS || 1) };
  return new Promise((resolve) => {
    const p = spawn(binarioDoPoC(), [arq], { cwd: DIR_POC, env, stdio: ['ignore', 'inherit', 'inherit'] });
    p.on('error', () => c.falhar('não consegui iniciar o servidor'));
    p.on('exit', (codigo) => resolve(codigo === null ? 1 : codigo));
  });
}

module.exports = {
  DIR_APP, DIR_POC, DIR_LAB, modo, rodar, fimTexto, envNpm, apagarArvore, copiarArvore, instalados, versaoDaTag,
  arquivoPoc, conferirCarga, prepararBinarioNode, prepararProjetoNpm, prepararPacotesNpm, prepararExtra, conferirVersao,
  executarPoC, servidor, binarioDoPoC, envDoPoC, lerJSON, rotuloRuntime,
};

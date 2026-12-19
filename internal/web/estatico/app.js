"use strict";

// Site do Batedor (F7): uma página, rotas por hash (#/rodada/3 é o link que o export do Sentinela
// usa). Regra de segurança: todo dado vindo da API entra na página por textContent — nunca como
// HTML. A única exceção é o laudo, que o servidor já devolve escapado (MarkdownParaHTML).

// ---------- utilidades ----------

function el(tag, classe, texto) {
  const e = document.createElement(tag);
  if (classe) e.className = classe;
  if (texto !== undefined && texto !== null) e.textContent = String(texto);
  return e;
}

// trocar: como replaceChildren, mas pulando null/false (replaceChildren escreveria "null").
function trocar(pai, ...lista) {
  pai.replaceChildren();
  return filhos(pai, ...lista);
}

function filhos(pai, ...lista) {
  for (const f of lista) if (f !== null && f !== undefined && f !== false) pai.append(f);
  return pai;
}

function selo(valor) {
  const v = valor === undefined || valor === null || valor === "" ? "—" : String(valor);
  return el("span", "selo " + v.toLowerCase().replace(/[^a-z_]/g, ""), v);
}

function link(texto, href) {
  const a = el("a", "", texto);
  a.href = href;
  return a;
}

function botao(texto, acao, secundario) {
  const b = el("button", secundario ? "secundario" : "", texto);
  b.type = "button";
  b.addEventListener("click", async (ev) => {
    const alvo = ev.currentTarget;
    alvo.disabled = true;
    try { await acao(); } catch (e) { aviso("falha: " + e.message, true); } finally { alvo.disabled = false; }
  });
  return b;
}

function quando(iso) {
  if (!iso) return "—";
  // as etapas gravam UTC sem o "Z" (ex.: 2026-12-18T21:27:22); sem ele o navegador leria como hora local
  const s = /^\d{4}-\d\d-\d\dT\d\d:\d\d(:\d\d(\.\d+)?)?$/.test(String(iso)) ? iso + "Z" : iso;
  const d = new Date(s);
  return isNaN(d) ? String(iso) : d.toLocaleString("pt-BR");
}

function num(v, casas) {
  if (v === undefined || v === null || v === "") return "—";
  const n = Number(v);
  return isNaN(n) ? String(v) : (casas === undefined ? String(n) : n.toFixed(casas));
}

function json(v) {
  try { return JSON.stringify(v, null, 2); } catch (e) { return String(v); }
}

function pre(texto, classe) {
  const p = el("pre", classe || "");
  p.textContent = texto === undefined || texto === null || texto === "" ? "(vazio)" : String(texto);
  return p;
}

function cartao(titulo, ...conteudo) {
  const s = el("section", "cartao");
  if (titulo) s.append(el("h2", "", titulo));
  return filhos(s, ...conteudo);
}

function mini(texto) { return el("p", "mini", texto); }

// tabela: colunas = [{t: "título", v: (linha) => texto|Node}], ao clicar abre `abrir(linha)`.
function tabela(colunas, linhas, abrir, vazio) {
  const t = el("table");
  const th = el("tr");
  for (const c of colunas) th.append(el("th", "", c.t));
  t.append(filhos(el("thead"), th));
  const tb = el("tbody");
  if (!linhas || !linhas.length) {
    const td = el("td", "mini", vazio || "nada ainda");
    td.colSpan = colunas.length;
    tb.append(filhos(el("tr"), td));
  } else {
    for (const l of linhas) {
      const tr = el("tr", abrir ? "clicavel" : "");
      for (const c of colunas) {
        const v = c.v(l);
        const td = el("td", c.c || "");
        if (v instanceof Node) td.append(v); else td.textContent = v === undefined || v === null || v === "" ? "—" : String(v);
        tr.append(td);
      }
      if (abrir) tr.addEventListener("click", (ev) => { if (ev.target.tagName !== "A" && ev.target.tagName !== "BUTTON") abrir(l); });
      tb.append(tr);
    }
  }
  t.append(tb);
  return filhos(el("div", "rolagem"), t);
}

// pares: lista de [rótulo, valor] como tabela de duas colunas.
function pares(lista) {
  const t = el("table", "pares");
  const tb = el("tbody");
  for (const [k, v] of lista) {
    if (v === undefined) continue;
    const tr = el("tr");
    tr.append(el("th", "", k));
    const td = el("td");
    if (v instanceof Node) td.append(v); else td.textContent = v === null || v === "" ? "—" : String(v);
    tr.append(td);
    tb.append(tr);
  }
  t.append(tb);
  return t;
}

function aviso(texto, erro) {
  const a = document.getElementById("aviso");
  a.textContent = texto;
  a.className = "aviso" + (erro ? " erro" : "");
  a.hidden = !texto;
  if (texto && !erro) setTimeout(() => { if (a.textContent === texto) a.hidden = true; }, 6000);
}

async function api(caminho, opcoes) {
  const o = Object.assign({ credentials: "same-origin" }, opcoes || {});
  o.headers = Object.assign({ "X-Batedor": "1" }, o.headers || {});
  if (o.corpo !== undefined) {
    o.method = o.method || "POST";
    o.headers["Content-Type"] = "application/json";
    o.body = JSON.stringify(o.corpo);
    delete o.corpo;
  }
  const r = await fetch(caminho, o);
  if (r.status === 401) { location.href = "/entrar"; throw new Error("sessão expirada"); }
  let dados = null;
  try { dados = await r.json(); } catch (e) { dados = null; }
  if (!r.ok) throw new Error((dados && dados.erro) || ("HTTP " + r.status));
  return dados;
}

async function enfileirar(tipo, parametros) {
  const r = await api("/api/jobs", { corpo: { tipo, parametros: parametros || {} } });
  aviso(tipo + " enfileirado: job #" + r.id);
  return r.id;
}

// ---------- roteador ----------

let temporizador = null;
let geracao = 0;

function aoVivo(fn, ms) {
  const minha = geracao;
  if (temporizador) clearInterval(temporizador);
  temporizador = setInterval(() => { if (minha === geracao && !document.hidden) fn().catch((e) => aviso("falha ao atualizar: " + e.message, true)); }, ms || 5000);
}

const rotas = [
  [/^\/?$/, telaPainel],
  [/^\/acopladores$/, telaAcopladores],
  [/^\/acoplador\/(\d+)$/, telaAcoplador],
  [/^\/nova$/, telaNova],
  [/^\/rodadas$/, telaRodadas],
  [/^\/rodada\/(\d+)$/, telaRodada],
  [/^\/rodada\/(\d+)\/item\/(\d+)$/, telaItem],
  [/^\/rodada\/(\d+)\/laudo$/, telaLaudo],
  [/^\/mapas$/, telaMapas],
  [/^\/mapa\/(\d+)$/, telaMapa],
  [/^\/modelos$/, telaModelos],
  [/^\/chamadas$/, telaChamadas],
  [/^\/chamada\/(\d+)$/, telaChamada],
  [/^\/log$/, telaLog],
  [/^\/job\/(\d+)$/, telaJob],
  [/^\/api$/, telaAPI],
];

async function rotear() {
  geracao++;
  if (temporizador) { clearInterval(temporizador); temporizador = null; }
  const caminho = (location.hash || "#/").slice(1).split("?")[0];
  const tela = document.getElementById("tela");
  // enquanto a tela nova carrega, a antiga fica apagada e não aceita clique: um botão dela
  // agiria sobre o objeto da tela anterior (ex.: comprovar a rodada errada)
  tela.classList.add("carregando");
  tela.inert = true;
  for (const a of document.querySelectorAll("#menu a")) {
    const alvo = a.getAttribute("href").slice(1);
    a.classList.toggle("ativo", alvo === "/" ? caminho === "/" || caminho === "" : caminho.startsWith(alvo.replace(/s$/, "")));
  }
  for (const [rx, fn] of rotas) {
    const m = caminho.match(rx);
    if (m) {
      const minha = geracao;
      const corpo = el("div");
      try {
        await fn(corpo, ...m.slice(1));
        if (minha === geracao) tela.replaceChildren(corpo);
      } catch (e) {
        if (minha === geracao) tela.replaceChildren(cartao("Erro", el("p", "erro", e.message)));
      } finally {
        if (minha === geracao) { tela.classList.remove("carregando"); tela.inert = false; }
      }
      return;
    }
  }
  tela.replaceChildren(cartao("Não existe", mini("Esta tela não existe."), link("voltar ao painel", "#/")));
  tela.classList.remove("carregando");
  tela.inert = false;
}

function ir(hash) { location.hash = hash; }

// ---------- Painel ----------

function linhaRodadaViva(r) {
  if (!r) return mini("Nenhuma rodada no ar.");
  const pct = r.horas ? Math.min(100, Math.round((Number(r.corrido_h) / Number(r.horas)) * 100)) : 0;
  const barra = el("div", "barra-tempo");
  const dentro = el("div", "barra-tempo-dentro");
  dentro.dataset.pct = String(Math.round(pct / 5) * 5);
  barra.append(dentro);
  return filhos(el("div"),
    filhos(el("p"), link("Rodada #" + r.id + " — " + r.acoplador, "#/rodada/" + r.id), " ", selo(r.situacao), r.duble ? selo("dublê") : null),
    barra,
    pares([
      ["relógio", num(r.corrido_h, 2) + " h de " + num(r.horas) + " h (restam " + num(r.restante_h, 2) + " h)"],
      ["fase", r.fase], ["tag", r.tag_atual], ["estado", r.estado],
      ["ciclos · hipóteses · lab · comprovados", [r.ciclos, r.hipoteses, r.submetidas, r.comprovados].join(" · ")],
      ["indisponíveis · chamadas", r.indisponiveis + " · " + r.chamadas],
      ["parada pedida", r.parar_pedido ? "sim" : "não"],
    ]));
}

function tabelaJobs(jobs) {
  return tabela([
    { t: "#", v: (j) => j.id }, { t: "tipo", v: (j) => j.tipo }, { t: "estado", v: (j) => selo(j.estado) },
    { t: "criado", v: (j) => quando(j.criado_em), c: "mini" }, { t: "erro", v: (j) => j.erro || "", c: "mini" },
  ], jobs, (j) => ir("#/job/" + j.id), "nenhum job ainda");
}

async function telaPainel(corpo) {
  const desenhar = async () => {
    const d = await api("/api/estado");
    const comps = tabela([
      { t: "nome", v: (c) => c.nome }, { t: "papel", v: (c) => c.papel },
      { t: "situação", v: (c) => selo(c.vivo ? "vivo" : "parado") },
      { t: "docker (pelo proxy)", v: (c) => selo(c.estado && c.estado.docker ? c.estado.docker.resultado : "") },
      { t: "arauto", v: (c) => selo(c.estado && c.estado.arauto ? c.estado.arauto.resultado : "") },
      { t: "job atual", v: (c) => (c.estado && c.estado.job_atual ? link("#" + c.estado.job_atual, "#/job/" + c.estado.job_atual) : "—") },
      { t: "última notícia", v: (c) => "há " + c.idade_segundos + " s", c: "mini" },
    ], d.componentes, null, "nenhum componente deu notícia ainda (o worker está de pé?)");
    const cand = tabela([
      { t: "rodada", v: (c) => link("#" + c.rodada_id + " " + c.acoplador, "#/rodada/" + c.rodada_id) },
      { t: "onde", v: (c) => c.onde, c: "mono" }, { t: "classe", v: (c) => c.classe }, { t: "tag", v: (c) => c.tag },
      { t: "etapa 9", v: (c) => selo(c.etapa9) }, { t: "pronto", v: (c) => (c.pronto ? "sim" : "não") },
    ], d.candidatas, (c) => ir("#/rodada/" + c.rodada_id + "/item/" + c.n), "nenhuma CVE_CANDIDATA ainda");
    corpo.replaceChildren(
      filhos(el("div", "acoes"),
        botao("Rodar diagnóstico", async () => ir("#/job/" + (await enfileirar("diagnostico")))),
        botao("Sondar arauto", async () => ir("#/job/" + (await enfileirar("sondar_arauto"))), true),
        link("Nova rodada", "#/nova")),
      cartao("Componentes", mini("Indisponível não é reprovado: é ausência de evidência."), comps),
      cartao("Rodada no ar", linhaRodadaViva(d.rodada_viva)),
      cartao("Últimas CVE_CANDIDATA", mini("CVE_CANDIDATA é o teto da máquina: CVE quem atribui é o fornecedor, depois de um humano reportar."), cand),
      cartao("Jobs recentes", tabelaJobs(d.jobs)));
  };
  await desenhar();
  aoVivo(desenhar);
}

// ---------- Job ----------

async function telaJob(corpo, id) {
  let ultimo = 0;
  const eventos = el("div", "log");
  const cab = el("div");
  const desenhar = async () => {
    const d = await api("/api/jobs/" + id);
    const j = d.job;
    let rodada = null;
    if (j.tipo === "rodada" || j.tipo === "rodada_comprovar") {
      const rs = await api("/api/rodadas");
      rodada = (rs.rodadas || []).find((r) => r.job_id === j.id) || null;
      if (!rodada && j.parametros && j.parametros.rodada) rodada = { id: j.parametros.rodada };
    }
    const verif = j.resultado && j.resultado.verificacoes;
    trocar(cab, 
      cartao("Job #" + j.id + " — " + j.tipo,
        pares([["estado", selo(j.estado)], ["worker", j.worker], ["criado", quando(j.criado_em)], ["iniciado", quando(j.iniciado_em)],
          ["terminado", quando(j.terminado_em)], ["erro", j.erro || ""],
          ["rodada", rodada ? link("abrir a rodada #" + rodada.id, "#/rodada/" + rodada.id) : undefined],
          ["acoplador", (j.tipo === "acoplador_adicionar" || j.tipo === "acoplador_testar") && j.resultado && j.resultado.acoplador
            ? link("abrir o acoplador #" + j.resultado.acoplador + (j.resultado.passou ? " (autoteste passou: aprovar lá)" : ""), "#/acoplador/" + j.resultado.acoplador) : undefined]]),
        el("h3", "", "Parâmetros"), pre(json(j.parametros))),
      verif ? cartao("Verificações", tabela([
        { t: "verificação", v: (v) => v.nome }, { t: "resultado", v: (v) => selo(v.resultado) }, { t: "detalhe", v: (v) => v.detalhe, c: "mini" },
      ], verif)) : null,
      j.resultado ? filhos(el("details", "cartao"), el("summary", "", "Resultado (JSON)"), pre(json(j.resultado))) : null);
    for (const e of d.eventos) {
      if (e.id <= ultimo) continue;
      ultimo = e.id;
      eventos.append(linhaDeLog(e));
    }
    if (j.estado !== "pendente" && j.estado !== "rodando" && temporizador) { clearInterval(temporizador); temporizador = null; }
  };
  await desenhar();
  filhos(corpo, cab, cartao("Eventos (ao vivo)", eventos));
  aoVivo(desenhar, 3000);
}

function linhaDeLog(e) {
  const l = el("div", "linha-log " + String(e.nivel || "").replace(/[^a-z]/g, ""));
  filhos(l, el("span", "mini", quando(e.criado_em) + " "), e.job_id ? link("#" + e.job_id, "#/job/" + e.job_id) : null,
    el("span", "", " [" + e.nivel + "] " + e.mensagem));
  return l;
}

// ---------- Acopladores ----------

async function telaAcopladores(corpo) {
  const d = await api("/api/acopladores");
  const imagem = el("input");
  imagem.placeholder = "imagem local, ex.: batedor-acoplador-laravel:1";
  imagem.id = "imagem";
  const rot = el("label", "", "Imagem");
  rot.htmlFor = "imagem";
  const form = filhos(el("div", "linha-form"), rot, imagem,
    botao("Adicionar", async () => {
      if (!imagem.value.trim()) throw new Error("informe a imagem");
      ir("#/job/" + (await enfileirar("acoplador_adicionar", { imagem: imagem.value.trim() })));
    }));
  const lista = tabela([
    { t: "id", v: (a) => a.id }, { t: "nome", v: (a) => a.nome }, { t: "versão", v: (a) => a.versao }, { t: "tipo", v: (a) => a.tipo },
    { t: "estado", v: (a) => selo(a.estado) }, { t: "imagem", v: (a) => a.imagem, c: "mono" },
    { t: "digest", v: (a) => String(a.digest || "").slice(0, 19), c: "mono mini" },
    { t: "ações", v: (a) => acoesAcoplador(a, () => rotear()) },
  ], d.acopladores, (a) => ir("#/acoplador/" + a.id), "nenhum acoplador: adicione a imagem de um");
  filhos(corpo,
    cartao("Adicionar acoplador", mini("Só a imagem local: o Batedor inspeciona, lê o manifesto, valida, roda o autoteste e registra pelo digest. Depois, aprove."), form),
    cartao("Acopladores", lista));
}

function acoesAcoplador(a, depois) {
  const box = el("div", "acoes-mini");
  box.append(botao("Retestar", async () => ir("#/job/" + (await enfileirar("acoplador_testar", { id: a.id }))), true));
  if (a.estado === "autoteste_passou") {
    box.append(botao("Aprovar", async () => { await api("/api/acopladores/" + a.id + "/aprovar", { corpo: {} }); aviso("acoplador " + a.nome + " aprovado"); depois(); }));
  }
  if (a.estado !== "desativado") {
    box.append(botao("Desativar", async () => {
      if (!confirm("Desativar o acoplador " + a.nome + " (id " + a.id + ")?")) return;
      await api("/api/acopladores/" + a.id + "/desativar", { corpo: {} }); aviso("acoplador desativado"); depois();
    }, true));
  }
  return box;
}

async function telaAcoplador(corpo, id) {
  const a = await api("/api/acopladores/" + id);
  const at = a.autoteste || {};
  const tag = el("input");
  tag.placeholder = "tag, ex.: v13.37.0";
  const acoesTag = a.estado === "aprovado" ? cartao("Mapa e lab de uma tag",
    mini("O mapa ordena o que ler (nunca exclui); a prova do lab roda os controles positivo, negativo, harness e rede na tag real."),
    filhos(el("div", "linha-form"), tag,
      botao("Gerar mapa", async () => ir("#/job/" + (await enfileirar("mapa", { acoplador: a.nome, tag: tag.value.trim() })))),
      botao("Provar o lab", async () => ir("#/job/" + (await enfileirar("lab_controle", { acoplador: a.nome, tag: tag.value.trim() }))), true),
      botao("Retro-teste em todas as tags", async () => ir("#/job/" + (await enfileirar("mapa_retro_todas", { acoplador: a.nome }))), true))) : null;
  filhos(corpo,
    cartao("Acoplador " + a.nome + " " + a.versao + " (id " + a.id + ")",
      pares([["estado", selo(a.estado)], ["tipo", a.tipo], ["imagem", a.imagem], ["digest", a.digest],
        ["repositório", a.repositorio ? a.repositorio.nome + " — " + a.repositorio.url : ""],
        ["depende", (a.depende || []).join(", ")], ["comandos", (a.comandos || []).join(", ")],
        ["grupos de prompt", (a.grupos_de_prompt || []).join(", ")],
        ["adicionado", quando(a.adicionado_em)], ["testado", quando(a.testado_em)], ["aprovado", quando(a.aprovado_em)]]),
      acoesAcoplador(a, () => rotear())),
    acoesTag,
    cartao("Autoteste", tabela([
      { t: "verificação", v: (v) => v.nome }, { t: "resultado", v: (v) => selo(v.resultado) }, { t: "detalhe", v: (v) => v.detalhe, c: "mini" },
    ], at.verificacoes, null, "sem autoteste")),
    filhos(el("details", "cartao"), el("summary", "", "Manifesto (como a imagem devolveu)"), pre(json(a.manifesto))));
}

// ---------- Nova rodada ----------

const HORAS = ["0.1", "0.25", "0.5", "1", "2", "4", "8", "12", "24", "48", "72"];
const OPCOES = [
  ["memoria", "gravar a memória (o que foi testado e o resultado)", true],
  ["memoria_use", "usar a memória: não repete hipótese decidida e retoma a cobertura", false],
  ["parar_no_primeiro", "encerrar no primeiro COMPROVADO", false],
  ["reencontro", "prova de método: esconder do ciclo as CVEs conhecidas que afetam a tag", false],
  ["desde_a_mais_antiga", "todas as versões suportadas, da mais antiga", false],
  ["atualizar", "buscar tags novas no remoto antes de escolher a versão", false],
  ["sem_sob_medida", "o comprovador não pode pedir lab sob medida", false],
  ["sem_mapa", "ler na ordem de reincidência, sem o mapa", false],
  ["refazer_lab", "montar o lab do zero", false],
  ["sem_comprovacao", "encerrar sem a etapa 8", false],
  ["sem_rede", "etapa 8 sem as consultas vivas de ineditismo", false],
  ["sem_reproducao", "encerrar sem a etapa 9", false],
  ["duble", "ensaio de ponta a ponta: lab de verdade, NENHUM modelo (respostas roteirizadas)", false],
];

function seletor(id, valores, atual, rotulos) {
  const s = el("select");
  s.id = id;
  valores.forEach((v, i) => {
    const o = el("option", "", rotulos ? rotulos[i] : v);
    o.value = v;
    if (String(v) === String(atual)) o.selected = true;
    s.append(o);
  });
  return s;
}

function campo(rotulo, controle, dica) {
  const l = el("label", "", rotulo);
  l.htmlFor = controle.id;
  return filhos(el("div", "campo"), l, controle, dica ? el("span", "mini", dica) : null);
}

async function telaNova(corpo) {
  const [acs, mods] = await Promise.all([api("/api/acopladores"), api("/api/modelos")]);
  const aprovados = (acs.acopladores || []).filter((a) => a.estado === "aprovado");
  if (!aprovados.length) {
    filhos(corpo, cartao("Nova rodada", mini("Nenhum acoplador aprovado."), link("adicionar e aprovar um acoplador", "#/acopladores")));
    return;
  }
  const acop = seletor("acop", aprovados.map((a) => a.nome), aprovados.find((a) => a.nome === "laravel") ? "laravel" : aprovados[0].nome);
  const versao = el("input");
  versao.id = "versao";
  versao.placeholder = "vazio = a mais recente suportada";
  versao.setAttribute("list", "tags");
  const tags = el("datalist");
  tags.id = "tags";
  const horas = seletor("horas", HORAS, "1");
  const cadeias = seletor("cadeias", ["0", "2", "3", "5", "10"], "3", ["desligadas", "a cada 2", "a cada 3", "a cada 5", "a cada 10"]);
  const consertos = seletor("consertos", ["0", "1", "2", "3", "4"], "2");
  const partes = el("select");
  partes.id = "partes";
  partes.multiple = true;
  partes.size = 8;
  const marcas = {};
  const caixas = el("div", "opcoes");
  for (const [k, texto, padrao] of OPCOES) {
    const c = el("input");
    c.type = "checkbox";
    c.id = "op-" + k;
    c.checked = padrao;
    marcas[k] = c;
    const l = el("label", "opcao");
    l.htmlFor = c.id;
    l.append(c, document.createTextNode(" " + texto));
    caixas.append(l);
  }
  const sugerir = async () => {
    const s = await api("/api/sugestoes?acoplador=" + encodeURIComponent(acop.value));
    tags.replaceChildren(...(s.tags || []).map((t) => { const o = el("option"); o.value = t.replace(/^v/, ""); return o; }));
    partes.replaceChildren(...(s.partes || []).map((p) => { const o = el("option", "", p); o.value = p; return o; }));
  };
  acop.addEventListener("change", () => sugerir().catch((e) => aviso(e.message, true)));
  await sugerir();
  const parametros = () => {
    const p = { acoplador: acop.value, horas: Number(horas.value), versao: versao.value.trim(),
      cadeias_a_cada: Number(cadeias.value), max_consertos: Number(consertos.value) };
    for (const k of Object.keys(marcas)) if (marcas[k].checked) p[k] = true;
    const ps = Array.from(partes.selectedOptions).map((o) => o.value);
    if (ps.length) p.partes = ps;
    return p;
  };
  const pol = mods.politica || {};
  filhos(corpo,
    cartao("Nova rodada",
      mini("Tudo por lista fechada. A espera por limite de modelo não conta no relógio. As etapas 8 e 9 rodam fora do relógio, no fim."),
      filhos(el("div", "grade"),
        campo("Acoplador", acop), campo("Versão", versao, "major (13) ou tag exata (13.37.0)"), tags,
        campo("Horas de caça", horas), campo("Cadeias", cadeias), campo("Consertos de PoC por hipótese", consertos),
        campo("Foco (partes)", partes, "nenhuma marcada = todas; Ctrl para várias")),
      el("h3", "", "Opções"), caixas,
      el("h3", "", "Casas e modelos"),
      mini("Política atual (#" + (mods.id || 0) + "): modo " + (pol.modo || "—") + " · casas " + (pol.casas || []).map((c) => c.nome).join(", ") + ". "),
      link("editar em Modelos", "#/modelos"),
      filhos(el("div", "acoes"),
        botao("Ensaio (sem modelo)", async () => ir("#/job/" + (await enfileirar("rodada_ensaio", parametros()))), true),
        botao("Iniciar rodada", async () => ir("#/job/" + (await enfileirar("rodada", parametros())))))));
}

// ---------- Rodadas ----------

async function telaRodadas(corpo) {
  const d = await api("/api/rodadas");
  filhos(corpo, cartao("Rodadas", tabela([
    { t: "#", v: (r) => r.id }, { t: "acoplador", v: (r) => r.acoplador }, { t: "situação", v: (r) => selo(r.situacao) },
    { t: "tag", v: (r) => r.tag_atual }, { t: "ciclos", v: (r) => r.ciclos }, { t: "hip.", v: (r) => r.hipoteses },
    { t: "lab", v: (r) => r.submetidas }, { t: "comprov.", v: (r) => r.comprovados }, { t: "candidatas", v: (r) => r.cve_candidatas },
    { t: "prontos", v: (r) => r.prontos }, { t: "horas", v: (r) => num(r.corrido_h, 2) + "/" + num(r.horas) },
    { t: "dublê", v: (r) => (r.duble ? "sim" : "") }, { t: "início", v: (r) => quando(r.criado_em), c: "mini" },
    { t: "estado", v: (r) => r.estado, c: "mini" },
  ], d.rodadas, (r) => ir("#/rodada/" + r.id), "nenhuma rodada ainda")));
}

const VEREDITOS = ["", "COMPROVADO", "REFUTADO", "REFUTADO_POR_EXECUCAO", "INVALIDO", "INDISPONIVEL", "NAO_SUBMETIDO"];
const ETAPA8 = ["", "CVE_CANDIDATA", "NAO_E_CVE", "CONHECIDA", "NAO_MEDIDO", "INDISPONIVEL"];

async function telaRodada(corpo, id) {
  const cab = el("div");
  const achados = el("div");
  const log = el("div", "log");
  let ultimoLog = 0;
  const fVer = seletor("f-veredito", VEREDITOS, "", VEREDITOS.map((v) => v || "todos os vereditos"));
  const fE8 = seletor("f-etapa8", ETAPA8, "", ETAPA8.map((v) => v || "toda etapa 8"));
  const fParte = seletor("f-parte", [""], "", ["todas as partes"]);
  const desenharItens = async () => {
    const q = new URLSearchParams();
    if (fVer.value) q.set("veredito", fVer.value);
    if (fE8.value) q.set("etapa8", fE8.value);
    if (fParte.value) q.set("parte", fParte.value);
    const d = await api("/api/rodadas/" + id + "/itens?" + q.toString());
    achados.replaceChildren(tabela([
      { t: "n", v: (i) => i.n }, { t: "parte", v: (i) => i.parte }, { t: "onde", v: (i) => i.onde, c: "mono" },
      { t: "classe", v: (i) => i.classe }, { t: "estado", v: (i) => i.estado }, { t: "veredito", v: (i) => selo(i.veredito) },
      { t: "etapa 8", v: (i) => selo(i.etapa8) }, { t: "etapa 9", v: (i) => selo(i.etapa9) }, { t: "pronto", v: (i) => (i.pronto ? "sim" : "") },
    ], d.itens, (i) => ir("#/rodada/" + id + "/item/" + i.n), "nenhum achado com este filtro"));
  };
  for (const f of [fVer, fE8, fParte]) f.addEventListener("change", () => desenharItens().catch((e) => aviso(e.message, true)));
  const opRede = el("input"); opRede.type = "checkbox"; opRede.id = "c-sem-rede";
  const opRepro = el("input"); opRepro.type = "checkbox"; opRepro.id = "c-sem-repro";
  const opRefazer = el("input"); opRefazer.type = "checkbox"; opRefazer.id = "c-refazer";
  const opc = (c, t) => { const l = el("label", "opcao"); l.htmlFor = c.id; l.append(c, document.createTextNode(" " + t)); return l; };
  const desenhar = async () => {
    const r = await api("/api/rodadas/" + id);
    const v = r.vivo || {};
    const viva = r.situacao === "rodando" || r.situacao === "encerrando";
    if (fParte.options.length === 1 && v.por_parte) {
      for (const p of Object.keys(v.por_parte).sort()) { const o = el("option", "", p); o.value = p; fParte.append(o); }
    }
    const porParte = v.por_parte ? Object.entries(v.por_parte).map(([k, x]) => Object.assign({ parte: k }, x)) : [];
    const modelos = v.modelos && typeof v.modelos === "object" ? v.modelos : null;
    const comp = v.comprovacao || null;
    const repro = v.reproducao || null;
    const acoes = filhos(el("div", "acoes"),
      r.situacao === "rodando" ? botao("Parar", async () => {
        if (!confirm("Pedir a parada da rodada #" + id + "? Ela encerra no fim do ciclo e comprova o que já achou.")) return;
        const x = await api("/api/rodadas/" + id + "/parar", { corpo: {} }); aviso(x.mensagem); await desenhar();
      }) : null,
      r.tem_laudo ? link("Ver laudo", "#/rodada/" + id + "/laudo") : null,
      r.tem_laudo ? link("Baixar laudo (.md)", "/api/rodadas/" + id + "/laudo?baixar=1") : null,
      r.tem_laudo ? link("Exportar para o Sentinela (.json)", "/api/integracao/laudos?execucao=" + id + "&incluir_viva=1&baixar=1") : null,
      r.job_id ? link("job #" + r.job_id, "#/job/" + r.job_id) : null);
    trocar(cab, 
      cartao("Rodada #" + r.id + " — " + r.acoplador + (r.duble ? " (dublê)" : ""),
        pares([["situação", selo(r.situacao)], ["estado", r.estado], ["fase", r.fase], ["tag", r.tag_atual],
          ["relógio", num(r.corrido_h, 2) + " h de " + num(r.horas) + " h (restam " + num(r.restante_h, 2) + " h)"],
          ["ciclos · hipóteses · lab · comprovados", [r.ciclos, r.hipoteses, r.submetidas, r.comprovados].join(" · ")],
          ["indisponíveis · chamadas", r.indisponiveis + " · " + r.chamadas],
          ["CVE_CANDIDATA · prontos para humano", r.cve_candidatas + " · " + r.prontos],
          ["etapa 8 em", quando(r.etapa8_em)], ["início", quando(r.criado_em)], ["fim", quando(r.terminado_em)],
          ["escolha da versão", v.escolha_da_versao], ["foco", (v.partes_em_foco || []).join(", ") || undefined],
          ["reencontro", v.reencontro ? (v.reencontro.escondidas || []).join(", ") + " escondidas em " + v.reencontro.tag : undefined],
          ["ressalva do lab", v.lab && v.lab.aviso ? v.lab.aviso : undefined],
          ["parâmetros", pre(json(r.parametros))]]),
        acoes),
      !viva ? cartao("Etapas 8 e 9",
        mini("Portões 0/1/2 (integridade, ineditismo ao vivo, modelo de ameaça) e o roteiro de reprodução conferido no lab. Rodam fora do relógio."),
        comp ? pares([["quando", quando(comp.quando)], ["com rede", comp.com_rede ? "sim" : "não"],
          ["por veredito", json(comp.por_veredito || {})], ["alcance do espelho", comp.alcance_do_espelho ? (comp.alcance_do_espelho.alcance + (comp.alcance_do_espelho.ressalva ? " — " + comp.alcance_do_espelho.ressalva : "")) : ""]]) : mini("ainda não rodaram"),
        repro ? pares([["etapa 9", repro.estado || json(repro.por_estado || {})], ["por quê", repro.por_que]]) : null,
        filhos(el("div", "opcoes"), opc(opRede, "sem rede (o portão 1 fica indisponível)"), opc(opRepro, "só a etapa 8"), opc(opRefazer, "refazer roteiros já CONFERIDOS")),
        filhos(el("div", "acoes"), botao(comp ? "Comprovar de novo (etapas 8/9)" : "Comprovar (etapas 8/9)", async () =>
          ir("#/job/" + (await enfileirar("rodada_comprovar", { rodada: Number(id), sem_rede: opRede.checked, sem_reproducao: opRepro.checked, refazer: opRefazer.checked })))))) : null,
      cartao("Cobertura", mini("partes tocadas: " + (v.partes_tocadas || []).length + " de " + (v.partes_no_total || "—") + " · passadas: " + (v.passadas || 0)),
        tabela([{ t: "parte", v: (p) => (p.cadeia ? "cadeia " + p.cadeia.id : p.parte) },
          { t: "ciclos", v: (p) => p.ciclos }, { t: "hipóteses", v: (p) => p.hipoteses }, { t: "arquivos vistos", v: (p) => p.arquivos_vistos },
          { t: "restam", v: (p) => (p.restam === null || p.restam === undefined ? "—" : p.restam) },
          { t: "cadeia", v: (p) => (p.cadeia ? p.cadeia.resumo : ""), c: "mini" }], porParte, null, "nenhuma parte tocada ainda")),
      modelos ? filhos(el("details", "cartao"), el("summary", "", "Modelos por papel"), pre(json(modelos))) : null);
    await desenharItens();
    if (r.job_id) {
      const d = await api("/api/log?job=" + r.job_id + (ultimoLog ? "&depois=" + ultimoLog : "&limite=80"));
      for (const e of d.eventos) log.append(linhaDeLog(e));
      if (d.ultimo) ultimoLog = d.ultimo;
    }
    return viva;
  };
  const viva = await desenhar();
  filhos(corpo, cab, cartao("Achados", filhos(el("div", "linha-form"), fVer, fE8, fParte), achados), cartao("Log da rodada", log));
  if (viva) aoVivo(desenhar, 5000);
}

// ---------- Item ----------

async function telaItem(corpo, id, n) {
  const d = await api("/api/rodadas/" + id + "/itens/" + n);
  const it = d.item || {};
  const h = it.hipotese || {};
  const e8 = d.etapa8;
  const e9 = d.etapa9;
  const portoes = e8 && e8.portoes ? Object.values(e8.portoes) : [];
  filhos(corpo,
    filhos(el("p"), link("← rodada #" + id, "#/rodada/" + id)),
    cartao("Achado " + it.n + " — " + (h.classe || "") + " em " + (h.onde || ""),
      pares([["parte", it.parte], ["tag", it.tag], ["estado", it.estado], ["veredito", selo(it.veredito)], ["por quê", it.por_que],
        ["regra", it.regra], ["nonce", it.nonce], ["consertos", it.consertos],
        ["etapa 8", it.comprovacao ? selo(it.comprovacao.veredito) : undefined],
        ["etapa 9", it.reproducao ? selo(it.reproducao.estado) : undefined],
        ["pronto para humano", it.reproducao ? (it.reproducao.pronto_para_humano ? "sim" : "não") : undefined]])),
    cartao("Hipótese", pares([["onde", h.onde], ["classe", h.classe], ["entrada", h.entrada], ["mecanismo", h.mecanismo], ["efeito", h.efeito],
      ["pré-condição", h.precondicao], ["como testar", h.como_testar]])),
    cartao("Revisor", pre(json(it.revisor))),
    cartao("PoC", it.poc ? pares([["o que observar", it.poc.o_que_observar], ["controle positivo", it.poc.controle_positivo], ["controle negativo", it.poc.controle_negativo]]) : null,
      pre(d.poc, "codigo")),
    cartao("Saída do lab", it.execucao ? pres(it.execucao) : null, pre(d.saida, "codigo")),
    cartao("Refutador", pre(json(it.refutador))),
    it.tentativas_poc ? cartao("Tentativas de PoC", tabela([
      { t: "#", v: (t) => t.tentativa }, { t: "nonce", v: (t) => t.nonce, c: "mono" }, { t: "veredito", v: (t) => selo(t.veredito) },
      { t: "por quê", v: (t) => t.por_que, c: "mini" }, { t: "saída", v: (t) => t.codigo_de_saida }, { t: "erro", v: (t) => t.erro || t.conserto_falhou || "", c: "mini" },
    ], it.tentativas_poc)) : null,
    it.lab_sob_medida ? filhos(el("details", "cartao"), el("summary", "", "Lab sob medida"), pre(json(it.lab_sob_medida))) : null,
    cartao("Modelos por papel", tabela([
      { t: "papel", v: (x) => x[0] }, { t: "casa/modelo", v: (x) => (x[1].casa || "") + "/" + (x[1].modelo || "") },
      { t: "separação", v: (x) => x[1].separacao || "" }, { t: "trocas", v: (x) => (x[1].trocas || []).join(", "), c: "mini" },
    ], Object.entries(it.modelos || {}))),
    e8 ? cartao("Etapa 8 — portões",
      pares([["veredito", selo(e8.veredito)], ["decidido em", e8.decidido_em], ["por quê", e8.por_que], ["incompleto", (e8.incompleto || []).join(", ")],
        ["ressalvas", (e8.ressalvas || []).join(" · ")], ["limite", e8.limite]]),
      tabela([{ t: "portão", v: (p) => p.portao }, { t: "estado", v: (p) => selo(p.estado) }, { t: "por quê", v: (p) => p.por_que, c: "mini" },
        { t: "ressalva", v: (p) => p.ressalva || "", c: "mini" }], portoes),
      filhos(el("details"), el("summary", "", "detalhe dos portões (JSON)"), pre(json(e8.portoes)))) : null,
    e9 ? cartao("Etapa 9 — roteiro de reprodução",
      pares([["estado", selo(e9.estado)], ["por quê", e9.por_que], ["resumo", e9.resumo], ["pronto para humano", e9.pronto_para_humano ? "sim" : "não"],
        ["observar", e9.observar], ["preparo", (e9.preparo || []).join(" · ")], ["limpar", (e9.limpar || []).join(" · ")]]),
      tabela([{ t: "n", v: (p) => p.n }, { t: "ação", v: (p) => p.acao }, { t: "comando", v: (p) => (typeof p.comando === "string" ? p.comando : json(p.comando)), c: "mono" },
        { t: "esperado", v: (p) => p.esperado, c: "mini" }], e9.passos),
      el("h3", "", "Código"), pre(e9.codigo, "codigo"),
      e9.conferencia ? filhos(el("details"), el("summary", "", "conferência no lab"), pre(json(e9.conferencia))) : null) : null);
}

function pres(x) {
  return pares([["estado", x.estado], ["nonce presente", x.tem_nonce ? "sim" : "não"], ["controle positivo", x.controle_positivo_ok ? "ok" : "não"],
    ["disparou", x.disparou ? "sim" : "não"], ["negativo quieto", x.negativo_quieto ? "sim" : "não"], ["linha do efeito", x.linha_do_efeito],
    ["código de saída", x.codigo_de_saida]]);
}

// ---------- Laudo ----------

async function telaLaudo(corpo, id) {
  const d = await api("/api/rodadas/" + id + "/laudo");
  const art = el("article", "laudo");
  // O servidor escapou todo o texto (MarkdownParaHTML só emite um conjunto fixo de tags sem
  // atributos), e a CSP proíbe script inline: esta é a única entrada de HTML no site.
  art.innerHTML = d.html;
  filhos(corpo,
    filhos(el("div", "acoes"), link("← rodada #" + id, "#/rodada/" + id), link("Baixar (.md)", "/api/rodadas/" + id + "/laudo?baixar=1"),
      link("Exportar para o Sentinela (.json)", "/api/integracao/laudos?execucao=" + id + "&incluir_viva=1&baixar=1")),
    filhos(el("section", "cartao"), art));
}

// ---------- Mapa ----------

async function telaMapas(corpo) {
  const d = await api("/api/mapas");
  filhos(corpo, cartao("Mapas e retro-testes",
    mini("Para gerar o mapa de uma tag ou o retro-teste, abra o acoplador aprovado."),
    tabela([{ t: "#", v: (m) => m.id }, { t: "acoplador", v: (m) => m.acoplador }, { t: "tag", v: (m) => m.tag }, { t: "tipo", v: (m) => m.tipo },
      { t: "resumo", v: (m) => resumoCurto(m.resumo), c: "mini" }, { t: "criado", v: (m) => quando(m.criado_em), c: "mini" }],
    d.mapas, (m) => ir("#/mapa/" + m.id), "nenhum mapa ainda")));
}

function resumoCurto(r) {
  if (!r || typeof r !== "object") return "";
  return Object.entries(r).filter(([, v]) => typeof v !== "object").slice(0, 6).map(([k, v]) => k + ": " + v).join(" · ");
}

// tabelaGenerica: lista de objetos → colunas das chaves do primeiro (valores-objeto em JSON curto).
function tabelaGenerica(lista, max) {
  if (!Array.isArray(lista) || !lista.length) return mini("(vazio)");
  const chaves = Object.keys(lista[0]).slice(0, max || 8);
  return tabela(chaves.map((k) => ({ t: k, v: (l) => (l[k] !== null && typeof l[k] === "object" ? JSON.stringify(l[k]).slice(0, 160) : l[k]), c: "mini" })), lista);
}

async function telaMapa(corpo, id) {
  const m = await api("/api/mapas/" + id);
  const resumo = m.resumo && typeof m.resumo === "object" ? m.resumo : {};
  const escalares = Object.entries(resumo).filter(([, v]) => v === null || typeof v !== "object");
  const blocos = [cartao("Mapa #" + m.id + " — " + m.acoplador + " " + m.tag + " (" + m.tipo + ")",
    pares(escalares.map(([k, v]) => [k, v])), mini("criado " + quando(m.criado_em)))];
  if (m.tipo === "retro_todas") {
    const fonte = m.retro && typeof m.retro === "object" ? m.retro : resumo;
    const linhas = fonte.linhas || fonte.alvos || null;
    blocos.push(cartao("Retro-teste: em que ciclo cada CVE conhecida seria lida (antes e com o mapa)",
      linhas ? tabela([{ t: "tag", v: (l) => l.tag }, { t: "CVE", v: (l) => l.cve }, { t: "arquivo", v: (l) => l.arquivo, c: "mono" },
        { t: "ciclo antigo", v: (l) => l.ciclo_antigo }, { t: "ciclo com mapa", v: (l) => l.ciclo_novo }, { t: "total", v: (l) => l.total }], linhas)
        : pre(json(fonte))));
  } else if (resumo.retro) {
    blocos.push(cartao("Retro-teste desta tag", tabelaGenerica(resumo.retro.alvos || [], 8)));
  }
  if (m.partes) blocos.push(cartao("Partes (ordem de caça)", tabelaGenerica(m.partes, 6)));
  if (m.arquivos) {
    blocos.push(cartao("Notas por arquivo (" + m.arquivos.length + " de " + m.arquivos_total + ", na ordem de leitura)",
      tabela([{ t: "pos.", v: (a) => a.dados.posicao }, { t: "arquivo", v: (a) => a.arquivo, c: "mono" }, { t: "nota", v: (a) => a.dados.nota },
        { t: "componente", v: (a) => a.dados.componente }, { t: "motivos", v: (a) => (a.dados.motivos || []).join(", "), c: "mini" }], m.arquivos)));
  }
  if (m.cadeias) {
    blocos.push(cartao("Cadeias (" + m.cadeias.length + " de " + m.cadeias_total + ")",
      tabela([{ t: "id", v: (c) => c.id, c: "mono" }, { t: "elos", v: (c) => (c.elos || []).map((e) => String(e.fqn || "").split("\\").pop()).join(" → "), c: "mini" },
        { t: "impacto", v: (c) => c.sink_impacto || c.impacto || "" }], m.cadeias)));
  }
  filhos(corpo, filhos(el("p"), link("← mapas", "#/mapas")), ...blocos);
}

// ---------- Modelos ----------

async function telaModelos(corpo) {
  const d = await api("/api/modelos");
  const copia = (v) => JSON.parse(JSON.stringify(v));
  const niveis = d.niveis || ["forte", "alternativo", "simples"];
  // Um estado só para os dois modos: o simplificado edita `pol` campo a campo (o que ele não mostra,
  // como `semente`, passa intacto); o completo é o JSON inteiro. Trocar de modo converte um no outro.
  let pol = copia(d.politica);
  let modo = localStorage.getItem("batedor.modelos.modo") === "completo" ? "completo" : "simplificado";
  const texto = el("textarea", "editor");
  texto.id = "politica";
  texto.spellcheck = false;
  const simples = el("div");
  const resultado = el("p", "mini");
  const bSimples = botao("Simplificado (campos)", async () => trocarModo("simplificado"), true);
  const bCompleto = botao("Completo (JSON)", async () => trocarModo("completo"), true);
  let coletar = () => pol;

  const lerJSON = () => { try { return JSON.parse(texto.value); } catch (e) { throw new Error("JSON inválido: " + e.message); } };
  const ler = () => (modo === "completo" ? lerJSON() : coletar());
  const marcar = () => {
    bSimples.className = modo === "simplificado" ? "" : "secundario";
    bCompleto.className = modo === "completo" ? "" : "secundario";
    simples.hidden = modo !== "simplificado";
    texto.hidden = modo !== "completo";
  };
  const trocarModo = (novo) => {
    if (novo === modo) return;
    if (novo === "simplificado") { pol = lerJSON(); desenhar(); } else { pol = coletar(); texto.value = json(pol); }
    modo = novo;
    localStorage.setItem("batedor.modelos.modo", modo);
    resultado.textContent = "";
    marcar();
  };
  const carregar = (p, msg) => { pol = copia(p); texto.value = json(pol); desenhar(); resultado.textContent = msg; resultado.className = "mini"; };

  // ----- modo simplificado -----
  const numero = (id, v) => { const i = el("input"); i.id = id; i.type = "number"; i.min = "0"; i.value = v === undefined || v === null ? "" : String(v); return i; };
  const caixa = (id, v, t) => { const i = el("input"); i.id = id; i.type = "checkbox"; i.checked = !!v; const l = el("label", "opcao"); l.htmlFor = id; l.append(i, document.createTextNode(" " + t)); return [i, l]; };
  const inteiro = (i) => { const n = parseInt(i.value, 10); return isNaN(n) || n < 0 ? 0 : n; };

  function desenhar() {
    const sug = el("datalist");
    sug.id = "sug-modelos";
    const nomes = new Set(d.sugestoes_modelo || []);
    for (const c of pol.casas || []) for (const m of Object.values(c.modelos || {})) if (m) nomes.add(m);
    for (const m of [...nomes].sort()) { const o = el("option"); o.value = m; sug.append(o); }
    const modelo = (id, v) => { const i = el("input"); i.id = id; i.value = v || ""; i.setAttribute("list", "sug-modelos"); i.placeholder = "modelo no arauto"; i.spellcheck = false; i.className = "modelo"; return i; };

    // casas
    const casas = (pol.casas || []).map((c) => Object.assign({}, c, { modelos: Object.assign({}, c.modelos) }));
    const linhasCasa = casas.map((c, k) => ({
      c,
      nome: (() => { const i = el("input"); i.id = "m-casa-" + k; i.value = c.nome || ""; i.placeholder = "ex.: openrouter"; i.className = "curto"; i.spellcheck = false; return i; })(),
      mods: Object.fromEntries(niveis.map((n) => [n, modelo("m-casa-" + k + "-" + n, (c.modelos || {})[n])])),
    }));
    const nomesCasas = () => linhasCasa.map((l) => l.nome.value.trim()).filter(Boolean);

    // gerais
    const fModo = seletor("m-modo", [...(d.modos || ["sorteio", "alternado"]), ...nomesCasas()], pol.modo,
      [...(d.modos || ["sorteio", "alternado"]).map((m) => m === "sorteio" ? "sorteio entre as casas" : m === "alternado" ? "alternado entre as casas" : m), ...nomesCasas().map((n) => "só a casa " + n)]);
    const fConc = numero("m-concorrencia", pol.concorrencia);
    const fEspera = numero("m-espera", pol.espera_s);
    const fMaxEsp = numero("m-max-esperas", pol.max_esperas);
    const fTent = numero("m-tentativas", pol.max_tentativas);
    const [fReserva, lReserva] = caixa("m-reserva", pol.reserva_automatica, "reserva automática (troca de modelo/casa quando um falha)");
    const [fMesmo, lMesmo] = caixa("m-mesmo", pol.mesmo_modelo, "um modelo só (validador = mesmo modelo; o laudo sinaliza)");

    // papéis
    const papeis = d.papeis || Object.keys(pol.papeis || {});
    const linhasPapel = papeis.map((nome) => {
      const c = (pol.papeis || {})[nome] || { nivel: "forte" };
      const casaPref = seletor("m-p-" + nome + "-casa", ["", ...nomesCasas()], c.casa_preferida || "", ["(qualquer)", ...nomesCasas()]);
      const fixos = el("input"); fixos.id = "m-p-" + nome + "-fixos"; fixos.value = (c.fixos || []).join(", "); fixos.placeholder = "casa/modelo, …"; fixos.spellcheck = false;
      return {
        nome, c,
        nivel: seletor("m-p-" + nome + "-nivel", niveis, c.nivel || "forte"),
        casa: casaPref,
        esforco: seletor("m-p-" + nome + "-esforco", ["", ...(d.esforcos || [])], c.esforco || "", ["(padrão)", ...(d.esforcos || [])]),
        tokens: numero("m-p-" + nome + "-tokens", c.max_tokens || ""),
        tempo: numero("m-p-" + nome + "-tempo", c.job_seconds || ""),
        fixos,
      };
    });

    coletar = () => {
      const p = copia(pol);
      p.casas = linhasCasa.map((l) => ({ nome: l.nome.value.trim(), modelos: Object.fromEntries(niveis.map((n) => [n, l.mods[n].value.trim()]).filter(([, m]) => m)) }));
      p.modo = fModo.value;
      p.concorrencia = inteiro(fConc);
      p.espera_s = inteiro(fEspera);
      p.max_esperas = inteiro(fMaxEsp);
      p.max_tentativas = inteiro(fTent);
      p.reserva_automatica = fReserva.checked;
      if (fMesmo.checked) p.mesmo_modelo = true; else delete p.mesmo_modelo;
      p.papeis = copia(pol.papeis || {}); // papel que a tela não lista passa intacto
      for (const l of linhasPapel) {
        const c = Object.assign({}, l.c, { nivel: l.nivel.value });
        const opc = { casa_preferida: l.casa.value, esforco: l.esforco.value, max_tokens: inteiro(l.tokens), job_seconds: inteiro(l.tempo),
          fixos: l.fixos.value.split(",").map((x) => x.trim()).filter(Boolean) };
        for (const [k, v] of Object.entries(opc)) { if (v === "" || v === 0 || (Array.isArray(v) && !v.length)) delete c[k]; else c[k] = v; }
        p.papeis[l.nome] = c;
      }
      return p;
    };
    const redesenhar = () => { pol = coletar(); desenhar(); };
    for (const l of linhasCasa) l.nome.addEventListener("change", redesenhar);

    // atalho: um modelo só em tudo
    const unico = modelo("m-unico", "");
    const bUnico = botao("Usar em todos os papéis", async () => {
      const m = unico.value.trim();
      if (!m) throw new Error("escreva o nome do modelo");
      const p = coletar();
      const casa = (m.includes(":") ? m.split(":")[0] : "unica").toLowerCase().replace(/[^a-z0-9_-]/g, "") || "unica";
      p.casas = [{ nome: casa, modelos: Object.fromEntries(niveis.map((n) => [n, m])) }];
      p.modo = casa;
      p.mesmo_modelo = true;
      for (const k of Object.keys(p.papeis || {})) { delete p.papeis[k].casa_preferida; delete p.papeis[k].fixos; }
      pol = p; desenhar();
      resultado.textContent = "um modelo só: " + m + " (ainda não salvo)"; resultado.className = "mini";
    }, true);

    const tabCasas = tabela([
      { t: "casa", v: (l) => l.nome },
      ...niveis.map((n) => ({ t: "modelo " + n, v: (l) => l.mods[n] })),
      { t: "", v: (l) => botao("remover", async () => { const p = coletar(); p.casas.splice(linhasCasa.indexOf(l), 1); pol = p; desenhar(); }, true) }],
    linhasCasa, null, "nenhuma casa: adicione uma");
    tabCasas.classList.add("tabela-form");
    const tabPapeis = tabela([
      { t: "papel", v: (l) => l.nome }, { t: "nível", v: (l) => l.nivel }, { t: "casa preferida", v: (l) => l.casa },
      { t: "esforço", v: (l) => l.esforco }, { t: "max tokens", v: (l) => l.tokens }, { t: "tempo (s)", v: (l) => l.tempo },
      { t: "modelos fixos", v: (l) => l.fixos }], linhasPapel);
    tabPapeis.classList.add("tabela-form");

    trocar(simples, sug,
      el("h3", "", "Atalho"),
      filhos(el("div", "linha-form"), unico, bUnico),
      mini("Escreva (ou escolha) um modelo do arauto e ele vira a única casa, em todos os níveis e papéis."),
      el("h3", "", "Geral"),
      filhos(el("div", "grade"),
        campo("modo de escolha da casa", fModo),
        campo("concorrência (chamadas ao mesmo tempo)", fConc),
        campo("espera por limite (s)", fEspera),
        campo("máximo de esperas", fMaxEsp),
        campo("tentativas no mesmo modelo", fTent)),
      filhos(el("div", "opcoes"), lReserva, lMesmo),
      el("h3", "", "Casas e modelos"),
      mini("Uma casa é um conjunto de modelos do arauto; cada nível (forte, alternativo, simples) aponta para um modelo."),
      tabCasas,
      filhos(el("div", "acoes"), botao("+ casa", async () => { const p = coletar(); p.casas.push({ nome: "", modelos: {} }); pol = p; desenhar(); }, true)),
      el("h3", "", "Papéis"),
      mini("Nível escolhe o modelo dentro da casa; casa preferida só muda a ordem; fixos (\"casa/modelo\") passam na frente de tudo."),
      tabPapeis);
  }

  texto.value = json(pol);
  desenhar();
  marcar();

  const papeisResumo = Object.entries(d.politica.papeis || {}).map(([k, v]) => Object.assign({ papel: k }, v));
  filhos(corpo,
    cartao("Política de modelos (#" + d.id + (d.id ? "" : ", a padrão") + ")",
      mini("Só o arauto. Uma política por instalação; validada antes de salvar; a anterior fica no histórico."),
      pares([["modo", d.politica.modo], ["casas", (d.politica.casas || []).map((c) => c.nome + " (" + Object.entries(c.modelos || {}).map(([n, m]) => n + ": " + m).join(", ") + ")").join(" · ")],
        ["concorrência", d.politica.concorrencia], ["espera por limite", d.politica.espera_s + " s × " + d.politica.max_esperas],
        ["reserva automática", d.politica.reserva_automatica ? "sim" : "não"], ["um modelo só", d.politica.mesmo_modelo ? "sim" : "não"]]),
      tabela([{ t: "papel", v: (p) => p.papel }, { t: "nível", v: (p) => p.nivel }, { t: "casa preferida", v: (p) => p.casa_preferida || "" },
        { t: "esforço", v: (p) => p.esforco || "" }, { t: "max tokens", v: (p) => p.max_tokens || "" }, { t: "fixos", v: (p) => (p.fixos || []).join(", ") }], papeisResumo)),
    cartao("Editar",
      filhos(el("div", "acoes"), el("span", "mini", "modo:"), bSimples, bCompleto),
      simples, texto, resultado,
      filhos(el("div", "acoes"),
        botao("Validar", async () => {
          const r = await api("/api/modelos/validar", { corpo: { politica: ler() } });
          resultado.textContent = r.valida ? "válida" : "inválida: " + r.erro;
          resultado.className = r.valida ? "mini ok" : "mini erro";
        }, true),
        botao("Salvar", async () => {
          const r = await api("/api/modelos", { corpo: { politica: ler() } });
          aviso("política salva (#" + r.id + ")"); rotear();
        }),
        botao("Carregar a padrão", async () => carregar(d.padrao, "padrão (um modelo só) carregada (ainda não salva)"), true),
        d.mista ? botao("Carregar a mista", async () => carregar(d.mista, "mista (claude + gpt) carregada (ainda não salva)"), true) : null,
        botao("Sondar arauto", async () => ir("#/job/" + (await enfileirar("sondar_arauto"))), true))),
    cartao("Histórico", tabela([{ t: "#", v: (h) => h.id }, { t: "autor", v: (h) => h.autor }, { t: "criada", v: (h) => quando(h.criada_em) },
      { t: "", v: (h) => botao("carregar no editor", async () => { const x = await api("/api/modelos/" + h.id); carregar(x.politica, "versão #" + h.id + " carregada (ainda não salva)"); }, true) }],
    d.historico, null, "nenhuma edição: vale a política padrão")));
}

// ---------- Chamadas ----------

async function telaChamadas(corpo) {
  const params = new URLSearchParams((location.hash.split("?")[1]) || "");
  const fRodada = el("input"); fRodada.placeholder = "rodada"; fRodada.value = params.get("rodada") || ""; fRodada.className = "curto";
  const fPapel = seletor("f-papel", ["", "classificador", "hipotese", "revisor", "comprovador", "juiz_lab", "refutador", "ameaca", "reprodutor", "conserto"], params.get("papel") || "",
    ["todos os papéis", "classificador", "hipotese", "revisor", "comprovador", "juiz_lab", "refutador", "ameaca", "reprodutor", "conserto"]);
  const fEstado = seletor("f-estado", ["", "ok", "cache", "erro", "recusa", "limite", "modelo_indisponivel"], params.get("estado") || "",
    ["todos os estados", "ok", "cache", "erro", "recusa", "limite", "modelo_indisponivel"]);
  const lista = el("div");
  const totais = el("div");
  let antes = 0;
  let acumulado = [];
  const carregar = async (mais) => {
    const q = new URLSearchParams();
    if (/^\d+$/.test(fRodada.value.trim())) q.set("rodada", fRodada.value.trim());
    if (fPapel.value) q.set("papel", fPapel.value);
    if (fEstado.value) q.set("estado", fEstado.value);
    if (mais && antes) q.set("antes", String(antes)); else acumulado = [];
    const d = await api("/api/chamadas?" + q.toString());
    acumulado = acumulado.concat(d.chamadas || []);
    if (acumulado.length) antes = acumulado[acumulado.length - 1].id;
    totais.replaceChildren(mini((d.totais || []).map((t) => t.estado + ": " + t.n + " (tokens " + (t.tokens_in || 0) + " → " + (t.tokens_out || 0) + ")").join(" · ") || "sem chamadas"));
    lista.replaceChildren(tabela([
      { t: "#", v: (c) => c.id }, { t: "quando", v: (c) => quando(c.quando), c: "mini" }, { t: "estado", v: (c) => selo(c.estado) },
      { t: "papel", v: (c) => c.papel }, { t: "casa/modelo", v: (c) => c.casa + "/" + (c.modelo_usado || c.modelo_pedido) },
      { t: "tokens", v: (c) => c.tokens_in + " → " + c.tokens_out }, { t: "ms", v: (c) => c.duracao_ms }, { t: "rodada", v: (c) => c.rodada_id || "" },
      { t: "rótulo", v: (c) => c.rotulo || "", c: "mini" }, { t: "erro", v: (c) => c.erro || "", c: "mini" },
    ], acumulado, (c) => ir("#/chamada/" + c.id), "nenhuma chamada com este filtro"));
  };
  for (const f of [fPapel, fEstado]) f.addEventListener("change", () => carregar(false).catch((e) => aviso(e.message, true)));
  fRodada.addEventListener("change", () => carregar(false).catch((e) => aviso(e.message, true)));
  await carregar(false);
  filhos(corpo, cartao("Chamadas ao LLM (diário)", mini("Corpo íntegro, recusas, limites e esperas. O token do arauto nunca é gravado."),
    filhos(el("div", "linha-form"), fRodada, fPapel, fEstado), totais, lista,
    filhos(el("div", "acoes"), botao("Mais antigas", () => carregar(true), true))));
}

async function telaChamada(corpo, id) {
  const c = await api("/api/chamadas/" + id);
  const msgs = c.corpo && Array.isArray(c.corpo.mensagens) ? c.corpo.mensagens : null;
  filhos(corpo,
    filhos(el("p"), link("← chamadas", "#/chamadas")),
    cartao("Chamada #" + c.id, pares([["quando", quando(c.quando)], ["estado", selo(c.estado)], ["papel", c.papel], ["casa", c.casa],
      ["modelo pedido · usado", c.modelo_pedido + " · " + (c.modelo_usado || "—")], ["tokens", c.tokens_in + " → " + c.tokens_out],
      ["duração", c.duracao_ms + " ms"], ["motivo do fim", c.motivo_fim], ["tentativas", c.tentativas], ["ticket", c.ticket], ["erro", c.erro],
      ["rodada", c.rodada_id ? link("#" + c.rodada_id, "#/rodada/" + c.rodada_id) : ""], ["rótulo", c.rotulo]])),
    msgs ? cartao("Mensagens", ...msgs.map((m) => filhos(el("div", "mensagem"), el("h3", "", m.role || "mensagem"), pre(m.content)))) : null,
    c.corpo && typeof c.corpo === "object" && "resposta" in c.corpo ? cartao("Resposta", pre(c.corpo.resposta)) : null,
    filhos(el("details", "cartao"), el("summary", "", "Corpo (JSON)"), pre(typeof c.corpo === "string" ? c.corpo : json(c.corpo))));
}

// ---------- Log ----------

async function telaLog(corpo) {
  const caixa = el("div", "log grande");
  const fNivel = seletor("f-nivel", ["", "info", "alerta", "erro"], "", ["todos os níveis", "info", "alerta", "erro"]);
  const fJob = el("input"); fJob.placeholder = "job"; fJob.className = "curto";
  const pausa = el("input"); pausa.type = "checkbox"; pausa.id = "pausa";
  const lp = el("label", "opcao"); lp.htmlFor = "pausa"; lp.append(pausa, document.createTextNode(" pausar"));
  let ultimo = 0;
  const filtro = () => {
    const q = new URLSearchParams();
    if (fNivel.value) q.set("nivel", fNivel.value);
    if (/^\d+$/.test(fJob.value.trim())) q.set("job", fJob.value.trim());
    return q;
  };
  const puxar = async () => {
    if (pausa.checked) return;
    const q = filtro();
    if (ultimo) q.set("depois", String(ultimo));
    const d = await api("/api/log?" + q.toString());
    const embaixo = caixa.scrollTop + caixa.clientHeight >= caixa.scrollHeight - 20;
    for (const e of d.eventos) caixa.append(linhaDeLog(e));
    while (caixa.childElementCount > 2000) caixa.firstChild.remove();
    if (d.ultimo) ultimo = d.ultimo;
    if (embaixo) caixa.scrollTop = caixa.scrollHeight;
  };
  const recomecar = () => { ultimo = 0; caixa.replaceChildren(); puxar().catch((e) => aviso(e.message, true)); };
  fNivel.addEventListener("change", recomecar);
  fJob.addEventListener("change", recomecar);
  await puxar();
  filhos(corpo, cartao("Log ao vivo", mini("Retoma de onde parou: só pede ao servidor o que veio depois da última linha."),
    filhos(el("div", "linha-form"), fNivel, fJob, lp), caixa));
  aoVivo(puxar, 3000);
}

// ---------- API ----------

async function telaAPI(corpo) {
  const d = await api("/api/rotas");
  filhos(corpo,
    cartao("API", mini("Cada tela tem a rota dela. Autenticação: a sessão do site ou `Authorization: Bearer <token da web>`; requisição que altera estado com sessão precisa do cabeçalho X-Batedor: 1. O export do Sentinela aceita também o token só de leitura da integração."),
      tabela([{ t: "método", v: (r) => r.metodo }, { t: "rota", v: (r) => r.rota, c: "mono" }, { t: "tela", v: (r) => r.tela }, { t: "para", v: (r) => r.para, c: "mini" }], d.rotas)),
    cartao("Tipos de job (lista fechada)", el("p", "mono", (d.tipos_de_job || []).sort().join(" · "))));
}

// ---------- início ----------

document.getElementById("sair").addEventListener("click", async () => {
  try { await api("/sair", { method: "POST" }); } finally { location.href = "/entrar"; }
});
window.addEventListener("hashchange", rotear);
rotear();

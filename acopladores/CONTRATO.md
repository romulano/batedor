# Contrato de acoplador — versão 1

Um **acoplador** ensina o Batedor a auditar uma linguagem ou um framework. É uma **imagem Docker
local** que responde a comandos. O Batedor faz tudo o que é genérico: clone, tags, corpus de
advisories, mapa, grafo, cadeias, LLM, veredito, portões, laudo e export. O acoplador só faz o que
depende da linguagem.

Para começar um acoplador novo, copie [`template/`](template/) e siga o [LEIAME](template/LEIAME.md).

## 1. A imagem

| exigência | valor |
|---|---|
| rótulo | `batedor.acoplador.contrato=1` (obrigatório) |
| rótulo | `batedor.acoplador.nome=<nome>`, igual ao `nome` do manifesto |
| entrypoint | `/batedor/bin/acoplador <comando> [argumentos]` |
| origem | **só local** (D10): o Batedor nunca baixa imagem de acoplador |

O Batedor fixa o **digest** na integração. Trocar a imagem gera um novo digest, e o novo digest
precisa de uma nova aprovação.

## 2. Como o Batedor roda um comando

Todo comando roda num container novo:

- sem rede (o lab da F4 é a exceção, declarada no manifesto);
- usuário sem privilégio e raiz somente leitura;
- `cap_drop ALL` e `no-new-privileges`;
- `/tmp` em tmpfs de 256 MiB;
- limites padrão: 2 GiB de memória, 256 processos e 10 min (indexar e alcance usam 3 GiB e 30 min).

O container é criado pelo proxy do Docker, e só com o rótulo `batedor.gerenciado=1`.

| montagem | modo | o que é |
|---|---|---|
| `/alvo` | só leitura | o código da tag, já extraído pelo Batedor (só os caminhos de `fonte.caminhos`; sem links simbólicos) |
| `/saida` | escrita | onde o comando grava os arquivos dele |

Variável de ambiente: `BATEDOR_CONTRATO=1`. O acoplador **nunca** recebe o token do arauto nem o banco.

### Códigos de saída

| código | significado |
|---|---|
| 0 | ok; a saída padrão é JSON |
| 2 | uso errado (comando malformado) |
| 3 | **não implementado**: o comando existe no contrato, mas este acoplador não o declara |
| outro | falha; a saída de erro vai para o registro do job |

Um comando que o manifesto não declara **tem de** responder 3, mesmo que a imagem base traga o
arquivo do comando. É assim que o autoteste descobre o que falta.

## 3. Comandos

| comando | obrigatório | entrada | saída |
|---|---|---|---|
| `manifesto` | sim | — | o manifesto (JSON) na saída padrão |
| `autoteste` | sim | a amostra da própria imagem | `{"verificacoes":[{"nome","resultado","detalhe"}],"passou":bool}` na saída padrão; arquivos em `/saida` |
| `indexar` | para o mapa | `/alvo` | `/saida/indice.jsonl` e `/saida/esqueleto.json` |
| `alcance` | para o mapa | `/alvo` | `/saida/alcance.json` |
| `preparar-lab` | para o lab | `/alvo` (a tag inteira) | `/saida/app` com as dependências instaladas, `/saida/instalados.json`; JSON `{estado, runtime, autoload, pacotes}` |
| `executar` | para o lab | `/app`, `/poc/<arquivo>` | a saída do PoC passa direto; o código de saída É o do PoC (124 = estourou o tempo) |
| `servidor` | sob medida | `/app`, `/poc/<arquivo>` | servidor HTTP em primeiro plano na `lab.porta_http` |

`resultado` de cada verificação é `passou` ou `reprovou`. Gravações em `/saida` devem ser atômicas
(grave num temporário e depois renomeie).

### 3.1 `indice.jsonl`

Uma linha JSON por registro, discriminada por `t`; os caminhos são relativos a `/alvo`.

```json
{"t":"simbolo","tipo":"metodo","fqn":"Ns\\A::m","arquivo":"src/A.php","linha":10,"linha_fim":20,"visibilidade":"public","estatico":0,"magico":0}
{"t":"chamada","de_fqn":"Ns\\A::m","nome_chamado":"n","sobre":"variavel","propriedade":"this","arquivo":"src/A.php","linha":12}
{"t":"erro","arquivo":"src/X.php","erro":"..."}
{"t":"resumo","arquivos":1742,"linhas":277358,"simbolos":16074,"chamadas":28368,"erros":0}
```

`tipo` do símbolo: `classe`, `interface`, `trait`, `enum`, `funcao` ou `metodo`. `sobre` da chamada: `estatico`, `variavel`, `propriedade`, `global` ou `expressao`. `visibilidade` é `null`
fora de método.

O `resumo` é a última linha e tem de bater com as contagens (o Batedor confere). Os arquivos de
`indice.ignorar` e os maiores que `indice.max_bytes` ficam de fora.

### 3.2 `esqueleto.json`

O esqueleto traz **todos** os arquivos com extensão de `fonte.extensoes`, inclusive os que o índice
ignora. A ordem é a de caminho comparado por partes:

```json
{"contrato":1,"arquivos":{"src/A.php":{
  "namespace":"Ns","classes":[{"tipo":"class","fqn":"Ns\\A","extends":["Ns\\Base"],"implements":[],"abstrata":false}],
  "traits":[],"metodos_publicos":["m($x)"],"sinais":["request"],"sinks":["desserializacao"],
  "foreach":0,"so_contrato":false,"bytes":1234,"tamanho":1234,"sha":"<sha1>"}}}
```

`sinais` e `sinks` são os **nomes** das entradas de `mapa.sinais` e `mapa.sinks` cujo regex casou
no arquivo. `bytes` conta caracteres e `tamanho` conta bytes em disco; a simulação de leitura usa
`tamanho`.

### 3.3 `alcance.json`

```json
{"contrato":1,"marcas":[{"arquivo":"src/.../TrimStrings.php","nivel":"global_padrao","origem":"Middleware.php::getGlobalMiddleware"}],"fontes_lidas":["..."]}
```

As marcas vêm na ordem em que foram lidas. O Batedor aplica as regras:

- vence o peso estritamente maior (`mapa.pesos_alcance`);
- com `alcance.herda`, propaga para a classe-mãe e os traits (ponto fixo de até 6 rodadas).

### 3.4 Lab

| comando | rede | montagens | ambiente |
|---|---|---|---|
| `preparar-lab` | **com rede** (única etapa) | `/alvo` só leitura (a tag inteira), `/saida` | `BATEDOR_TAG`, `BATEDOR_VERSAO` (tag sem `corpus.prefixo_tag`), `BATEDOR_TEMPO` |
| `preparar-lab extra` | com rede | `/app` só leitura, `/saida` (pasta à parte do sob medida) | `BATEDOR_PACOTES` (JSON nome→versão exata), `BATEDOR_VERSAO` |
| `executar <arquivo>` | nenhuma, ou a rede interna do sob medida | `/app` só leitura, `/poc` gravável, `/lab` só leitura (pacotes extras) | `BATEDOR_TEMPO`, `BATEDOR_EXTENSOES`, `LAB_*` |
| `executar --conferir` | nenhuma | `/app`, `/lab` | `BATEDOR_EXTENSOES` → JSON `{runtime, extensoes, versao, de}` |
| `servidor <arquivo>` | rede interna do sob medida (alias `app`) | `/app`, `/poc` só leitura, `/lab` | `BATEDOR_WORKERS`, `BATEDOR_EXTENSOES`, `LAB_*` |

O lab de uma tag fica em `$DADOS/labs/<acoplador>/<tag>/` e é reaproveitado enquanto o digest do
acoplador for o mesmo. O Batedor confere, depois do preparo e antes de cada PoC sob medida, que o
runtime e a versão do alvo são os da rodada (`lab.conferir`) e que a classe de versão vem de `/app`.

**Controles** (`lab.controles`, com `__NONCE__` trocado a cada execução). O veredito sai da mesma
tabela que julga as hipóteses, com refutador vazio:

| controle | veredito exigido |
|---|---|
| `positivo` | `COMPROVADO` |
| `negativo` | `REFUTADO_POR_EXECUCAO` |
| `harness` | `INVALIDO` |
| `rede` (opcional) | `REFUTADO_POR_EXECUCAO`: o PoC não alcança a internet |
| `trivial` (opcional) | `REFUTADO_POR_EXECUCAO`, sem nenhum `lab.sinais_de_queda`: o PoC que não faz nada não derruba o runtime (base do `lab estabilidade`) |
| `sob_medida` (opcional, com `lab.controle_sob_medida`) | `COMPROVADO`, numa rede interna com o serviço, a extensão, o pacote e o servidor pedidos |

O autoteste roda os controles no lab da **amostra**, sem rede (o `autoteste` do acoplador deixa
`/saida/lab-amostra/app`, não vazio, e `/saida/controle/`). `batedor lab controle --acoplador X --tag T`
roda todos no lab da tag real. Para linguagem cujo lab é o próprio runtime compilado (php-src: a tag
compilada com AddressSanitizer), há ainda:

- `batedor lab estabilidade --acoplador X --tag T [--vezes 300]`: roda o `trivial` N vezes; critério
  zero quedas e nenhum container sobrando — falso positivo de sanitizer vira achado falso;
- `batedor lab poc --acoplador X --tag T --arquivo poc.php`: roda um PoC qualquer (com `__NONCE__`
  trocado) e devolve o veredito, para o teste retro com o PoC de uma falha conhecida na tag
  vulnerável e na corrigida.

`preparar-lab extra` (pacotes do sob medida) é opcional: o acoplador sem pacotes recusa.

**Lab sob medida.** O pedido passa por várias barreiras antes de qualquer container:

- O **catálogo de serviços é do Batedor**: redis, memcached, mysql, mariadb, postgres e mailpit. Cada
  serviço roda com o usuário da própria imagem e grava só em tmpfs.
- O acoplador declara quais serviços fazem sentido (`lab.servicos`) e quais extensões vêm
  **compiladas e desligadas** na imagem (`lab.extensoes`).
- Pacotes extras seguem regras do manifesto: no máximo `max`, versão exata, nenhum `intocavel`, nenhum
  que o alvo já instale.
- A normalização recusa e registra o que sai do catálogo ou tenta trocar o runtime ou o alvo.

Na montagem:

- a rede é **interna**, sem internet;
- a imagem de serviço que não existir localmente só é baixada se o proxy permitir
  (`BATEDOR_PROXY_IMAGENS_PULL`);
- tudo (containers, rede e pasta dos pacotes) é apagado no fim, mesmo em erro.

## 4. O manifesto

O manifesto é um JSON. Campos desconhecidos são aceitos, para que um v1 mais novo possa trazer
opcionais, e o original fica guardado. Regex que **o acoplador** aplica são PCRE `/u`, escritos no
dialeto comum a Python e PCRE. Regex que **o Batedor** aplica são RE2: `mapa.sinks[].regex`,
`mapa.sensivel`, `particao.entradas_publicas`, `corpus.*` e `integridade`. O validador compila todos.

| campo | obrigatório | para quê |
|---|---|---|
| `batedor_acoplador` | sim | versão do contrato: `1` |
| `nome`, `versao`, `tipo`, `titulo` | sim | identidade. `nome`: `[a-z][a-z0-9-]{1,40}`; `versao`: semver; `tipo`: precisa estar habilitado (`BATEDOR_TIPOS_ACOPLADOR`, padrão `linguagem,framework`) |
| `linguagem` | — | rótulo da linguagem |
| `depende` | — | acopladores que precisam estar **aprovados** antes (ex.: `laravel` → `php`) |
| `comandos` | sim | o que a imagem implementa; tem de conter `manifesto` e `autoteste` |
| `pendente` | — | texto livre: o que ainda falta |
| `repositorio` | sim | `nome` (dono/projeto), `url` (https sem credenciais), `pacotes` (nomes no ecossistema) |
| `ecossistema` | — | `tipo` = de onde vêm as falhas conhecidas (etapa 0 e portão 1 da etapa 8): `packagist` (advisories do GitHub por pacote composer), `npm` (idem, por pacote npm, sem curinga), `ghsa_repo` (advisories publicadas no próprio repositório, `ghsa` = dono/projeto; para alvo sem pacote, como php-src) ou `nodejs_core` (índice do Node.js security-wg). `ghsa` |
| `versoes` | sim | `politica` (`majors_com_suporte` \| `ultima_estavel`), `tag` (regex da tag), `suporte` (tabela, obrigatória em `majors_com_suporte`; cada linha pode trazer `runtime`, o runtime exigido pela linha, para qualquer linguagem) |
| `fonte` | com `indexar` | `caminhos` extraídos da tag e `extensoes` indexadas |
| `particao` | — | `raiz` das partes da simulação, `avulsas` (pastas FORA da raiz que viram uma parte cada, com o nome do último segmento — ex.: php-src `raiz: ext`, `avulsas: [Zend, main, sapi/cli]`), `extensoes`, `entradas_publicas` (regex RE2) e `max_entradas_publicas`. Os arquivos direto na `raiz` (sem subpasta: `lib/http.js` com `raiz: lib`) formam uma parte com o nome do último segmento da raiz. A partição só conta fonte: arquivo fora de `fonte.caminhos` ou casando `indice.ignorar` não pesa na ordem, e parte sem fonte some |
| `indice` | — | `ignorar` (substrings), `max_bytes`, `sinks_de_funcao` |
| `alcance` | com `alcance` | `referencia` (regex que acha classes citadas), `arquivo_da_classe` (com `{caminho}`), `fim_do_metodo`, `herda`, `fontes` [{`arquivo`+`metodo` \| `arquivo` \| `lista` \| `pasta`, `nivel`}] — quem lê as fontes é o acoplador; `pasta` marca todo arquivo da fonte sob a pasta |
| `mapa` | com `indexar` | `pesos_alcance`, `nota`, `sinais`/`sinais_externos`, `sinks` [{`impacto`,`regex`}], `entradas`/`entradas_externas`, `impactos`, `peso_impacto`, `sensivel`, `separador_namespace`, `orcamento_codigo`, `foco`, `classificador` |
| `grafo` | — | cadeias (o grafo é centrado em MÉTODO `Classe::m`; em linguagem sem método, como o C do php-src, não declare o grupo `cadeia`): `alcance_de_entrada`, `sinal_de_entrada`, `metodo_de_entrada`, `utilitarios`, `genericos`, `sink_impacto`, `auto_referencia`, `este` e os limites |
| `corpus` | — | etapa 0: `prefixo_tag` (padrão `v`), `pacote_componente`, `componentes_por_titulo`, `caminho_componente`, `prefixo_fonte`/`prefixo_testes`, `ignorar_commits`, `palavras_ignoradas`, `classes`, `extras_retro` |
| `integridade` | — | portão 0 da etapa 8: `arquivo_fonte`, `metodo`, padrões de dublê, de saída de dublê e de ferramenta interna (RE2) |
| `ineditismo` | — | portão 1 da etapa 8: `pacote` (padrão: o primeiro de `repositorio.pacotes`), `repo_github` (padrão: tirado de `repositorio.url`), `termo_nvd`, `changelogs` (padrão `CHANGELOG.md`), `genericas` (palavras que não servem de termo de busca) |
| `severidade` | — | `partes_rebaixadas` |
| `sentinela` | — | `tags` do laudo exportado, `tag_versao` e `versao_linguagem` {`arquivo`, `chave` [caminho no JSON]} — de onde sai a versão da linguagem exigida pela tag (ex.: `composer.json` → `require.php`) |
| `lab` | com `preparar-lab` | `runtime`, `extensao_poc`, `codigos_rodou`, `tempo_preparo_s`, `tempo_poc_s`, `conferir` {`classe`,`constante`}, `porta_http`, `max_workers`, `max_servicos`, `max_extensoes`, `servicos`, `extensoes`, `pacotes` {`gerenciador`,`max`,`nome`,`versao`,`intocaveis`}, `intocaveis_texto`, `controles`, `controle_sob_medida`, `linguagem_poc` (rótulo do bloco de código pedido ao modelo), `inicio_poc` (como todo PoC começa), `falhas_poc` (textos da saída que marcam erro do harness), `sinais_de_queda` (textos que, na saída do controle `trivial`, provam que o próprio runtime caiu) |
| `prompts` | para caçar | chave → arquivo de texto dentro da imagem (ver 4.1). O grupo `base` exige `preparar-lab` e `executar` |

O exemplo completo é [`laravel/batedor/manifesto.json`](laravel/batedor/manifesto.json).

### 4.1 Prompts

O acoplador escreve os prompts; o Batedor só preenche os marcadores `{{nome}}` e lê a resposta.

- O caminho no manifesto é relativo e seguro (sem `..` e sem caminho absoluto).
- O `autoteste` copia cada bloco para `/saida/prompts/<chave>.txt`. O Batedor guarda a cópia em
  `$DADOS/acopladores/<id>/autoteste/prompts`.
- A caça usa essa cópia: a imagem não roda para montar um pedido.
- Bloco vazio, ou que faltou na cópia, reprova o autoteste.

Os blocos vêm em **grupos**. Um grupo vem inteiro ou não vem, e todo grupo opcional exige o `base`.

| grupo | blocos | liga |
|---|---|---|
| `base` | `hipotese.*`, `revisor.*`, `comprovador.sistema`, `comprovador.pedido`, `refutador.*` | a caça (etapas 1–7) |
| `cadeia` | `hipotese_cadeia.*` | hipóteses que atravessam partes |
| `sob_medida` | `comprovador.sob_medida`, `juiz_lab.*` | lab sob medida |
| `conserto` | `conserto.*` | conserto de PoC que deu erro de harness |
| `comprovacao` | `ameaca.sistema`, `ameaca.pedido`, `ameaca.alerta` | portão 2 da etapa 8 (modelo de ameaça). Sem ele, o portão usa o refutador como último recurso |
| `reproducao` | `reprodutor.sistema`, `reprodutor.pedido`, `reprodutor.ambiente` | etapa 9 (roteiro de reprodução conferido no lab) |

Para cada bloco o validador confere:

- os marcadores **exigidos** (ex.: `comprovador.pedido` precisa de `{{hipotese}}`, `{{nonce}}` e `{{codigo}}`);
- que não há marcador fora dos permitidos;
- os **campos** do JSON que o Batedor lê da resposta. Exemplos: `"hipoteses"`, `"onde"`, `"derrubou"`,
  `"veredito"`, `"cve_candidata"`, `"passos"`. Também os marcadores de execução `EXECUCAO_NONCE:`,
  `CONTROLE_POSITIVO_OK:`, `EFEITO_OBSERVADO:`, `CONTROLE_NEGATIVO_QUIETO:` e `ERRO_HARNESS:`.
  `comprovador.sistema` e `reprodutor.sistema` também precisam citar o rótulo `lab.linguagem_poc`.

A tabela completa (marcador por marcador) está em `internal/acoplador/prompts.go`
(`PromptsConhecidos`). Um prompt que não pede um campo produz uma resposta que o Batedor não entende, por isso o
autoteste reprova, e sem autoteste não há aprovação. Chave desconhecida, caminho inseguro e grupo
incompleto já são recusados no `adicionar`, pela validação do manifesto.

## 5. Integração

1. `batedor acoplador adicionar <imagem:tag>` (ou pelo site).
2. O Batedor inspeciona a imagem local, confere os rótulos, roda `manifesto`, valida e confere as
   dependências, e registra pelo digest.
3. **Autoteste**, sem LLM:
   - roda `autoteste`;
   - confere o formato de `indice.jsonl`, `esqueleto.json` e `alcance.json` e compara com o
     `esperado.json` da amostra;
   - recalcula a herança do alcance do lado do Batedor;
   - confirma que um comando não declarado responde 3;
   - valida os prompts copiados (4.1) e roda os controles do lab na amostra;
   - confere que nenhum container ficou para trás.
4. `batedor acoplador aprovar <id>`: só com o autoteste passando. Aprovar uma imagem desativa a
   versão aprovada anterior do mesmo nome.
5. Um autoteste que reprova depois (`batedor acoplador testar <id>`) **tira** a aprovação.

"""Extrai os casos dourados do MAPA a partir do código do cve-php (somente leitura).

Uso (sempre com -I -B, para não gravar __pycache__ no projeto antigo):
  python3 -I -B testdata/mapa/extrair.py <clone-bare> <corpus.json> <dados-temp> <saida.json.gz> \
          [<indice-antigo.jsonl> <mapa-antigo.json> <fonte-da-tag>]

- <dados-temp> vira CVEPHP_DADOS: tudo o que o código antigo grava (fonte das tags, mapas,
  retro) vai para lá. Nada é escrito no projeto antigo nem em /mnt/dados/cve-php.
- Roda o `retro_todas` do antigo e, por tag, guarda nota/alcance/posição de cada arquivo, a
  partição e o ciclo simulado (ordem antiga e com o mapa).
- Com os três últimos argumentos, também as cadeias do grafo antigo (índice + mapa antigos).
"""
import gzip, json, os, sys
os.environ["CVEPHP_DADOS"] = sys.argv[3]
os.environ.setdefault("CVEPHP_LOG", "WARNING")
sys.path.insert(0, "/run/media/ubuntu/externo/backup/cve-php")
from pathlib import Path
from cvephp import persistente, persistente_mapa as pm

clone, corpus = Path(sys.argv[1]), json.load(open(sys.argv[2], encoding="utf-8"))
saida = {"tags": {}}
tags = sorted({c.get("tag_anterior") for i in corpus.get("itens", [])
               for c in ((i.get("correcao") or {}).get("correcoes") or [])
               if c.get("tag_anterior") and (c.get("mais_provavel") or {}).get("arquivo")}, key=pm._v)
for t in tags:
    raiz = pm.fonte_da_tag(clone, t)
    mapa = pm.construir(None, raiz, t, corpus, usar_llm=False, salvar=False)
    part = persistente.partes(clone, t, corpus)
    antigo = pm.simular_visitas(part["lista"], raiz, None)
    novo = pm.simular_visitas(part["lista"], raiz, pm.notas(mapa))
    saida["tags"][t] = {
        "arquivos": {r: [a["nota"], a["alcance"], a["posicao"], a["motivos"]] for r, a in mapa["arquivos"].items()},
        "partes": part["lista"],
        "antigo": antigo, "novo": novo,
        "alvos": pm.alvos_retro(corpus, t, raiz),
    }
    print(t, len(mapa["arquivos"]), "arquivos", len(part["lista"]), "partes", file=sys.stderr)
saida["retro_todas"] = pm.retro_todas(clone, corpus)
saida["retro_todas"].pop("arquivo", None)

if len(sys.argv) > 7:
    from cvephp import persistente_grafo as pg
    simb, cham = pg._ler(Path(sys.argv[5]))
    mapa = json.load(open(sys.argv[6], encoding="utf-8"))
    g = pg.Grafo(simb, cham, mapa, Path(sys.argv[7]))
    cad = g.cadeias()
    saida["cadeias"] = {"cadeias": cad, "estatistica": {
        "metodos": len(g.metodo), "arestas": sum(len(v) for v in g.arestas.values()),
        "metodos_com_sink": len(g.sinks), "entradas": len(g.entradas()), "cadeias": len(cad)}}

with gzip.open(sys.argv[4], "wt", encoding="utf-8") as f:
    json.dump(saida, f, ensure_ascii=False, sort_keys=True)
print("ok", sys.argv[4], file=sys.stderr)

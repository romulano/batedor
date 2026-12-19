-- F6 — etapas 8 (comprovação: portões 0/1/2) e 9 (roteiro de reprodução conferido por execução).
-- O detalhe dos portões e dos roteiros fica em comprovacao.json e reproducao.json na pasta da
-- rodada; aqui fica o rótulo que o site filtra e conta.

ALTER TABLE item ADD COLUMN etapa8 TEXT NOT NULL DEFAULT '';   -- CVE_CANDIDATA | NAO_E_CVE | CONHECIDA | NAO_MEDIDO | INDISPONIVEL
ALTER TABLE item ADD COLUMN etapa9 TEXT NOT NULL DEFAULT '';   -- CONFERIDO | PARCIAL | NAO_CONFERIDO | SEM_LAB | INDISPONIVEL
ALTER TABLE item ADD COLUMN pronto INTEGER NOT NULL DEFAULT 0; -- pronto_para_humano (CVE_CANDIDATA e CONFERIDO)

ALTER TABLE rodada ADD COLUMN cve_candidatas INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rodada ADD COLUMN prontos INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rodada ADD COLUMN etapa8_em TEXT;

CREATE INDEX item_por_etapa8 ON item (rodada_id, etapa8);

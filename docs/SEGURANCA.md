# Batedor — checklist de segurança do site (PLANO §8)

Cada item diz **onde** está a regra e **como** foi conferido. "Teste" é um teste Go que roda no
`make verificar`. "Ao vivo" é a conferência feita no compose de teste em 18/12/2026 (F7).

| # | regra | onde | como foi conferido |
|---|---|---|---|
| 1 | Token sempre, inclusive no loopback: sessão (cookie assinado com HMAC do token, 12 h) ou `Authorization: Bearer` | `web/seguranca.go` (`exigirLogin`) | Teste `TestChecklistSeguranca` (toda rota de `rotasAPI` dá 401 sem credencial), `TestSemLogin`, `TestSessaoForjada`. Ao vivo: `GET /api/rodadas` sem token → 401 |
| 2 | Token só de leitura do Sentinela abre **só** `/api/integracao/laudos` | `web/integracao.go` | Teste `TestIntegracaoSentinela` |
| 3 | CSRF: com sessão, todo método que altera estado exige `X-Batedor: 1`; login confere `Origin` (recusa `null`); cookie `HttpOnly` + `SameSite=Strict` | `exigirLogin`, `entrar` | Testes `TestChecklistSeguranca` (todo POST com cookie e sem o cabeçalho → 403), `TestCookieECSRF`, `TestLoginRecusado` |
| 4 | Checagem de Host (contra DNS rebinding) em toda rota, menos `/saude` | `envoltorio` | Testes `TestHostNaoPermitido` e `TestChecklistSeguranca`. Ao vivo: `Host: evil.example` → 421 |
| 5 | CSP sem inline (`default-src 'none'; script-src 'self'; style-src 'self'`…), `nosniff`, `X-Frame-Options: DENY`, `no-store` | `politicaCSP`, `envoltorio` | Testes `TestCabecalhosDeSeguranca` e `TestChecklistSeguranca`. Também confere que nenhum modelo HTML tem script ou estilo inline nem handler `on*=`. O site não tem `style=`: a barra de tempo usa classes `data-pct` |
| 6 | Dado da API entra na página só por `textContent`. A única entrada de HTML é o laudo, que o servidor escapa (`MarkdownParaHTML`: só emite um conjunto fixo de tags sem atributos e não gera links) | `estatico/app.js`, `web/markdown.go` | Teste `TestMarkdownEscapaTudo` (`<script>`, `<img onerror>`, `javascript:` saem escapados). `TestChecklistSeguranca` confere que `innerHTML` aparece uma vez só e que não há `eval` nem `new Function` |
| 7 | Arquivo servido por **id do banco**, nunca por caminho vindo do usuário: o id leva à linha, a linha dá a pasta relativa e o nome do arquivo é fixo no código; tudo passa por `dentroDe` | `web/api.go` (`pastaDaRodada`, `apiMapa`), `comprovacao.FonteESaida` | Teste `TestPastaForaDosDados`: pasta adulterada no banco (`../../etc`) não é lida, e a resposta não conta o caminho. Ao vivo: `..` e `%2e%2e` → 404 |
| 8 | `.env*` bloqueado em qualquer rota; sem listagem de pasta em `/estatico/` | `envoltorio`, `Handler` | Teste `TestChecklistSeguranca`. Ao vivo: `/.env` e `/estatico/` → 404 |
| 9 | Sem stack trace nem detalhe interno na resposta: erro interno vira `{"erro":"erro interno"}` e o detalhe vai só para o log | `falhaInterna` | Teste `TestChecklistSeguranca` (tabela apagada → 500 genérico) |
| 10 | Argumentos por lista fechada: tipo de job da lista `tiposPermitidos`; os parâmetros de cada tipo são lidos numa estrutura própria (campo desconhecido é recusado), cada valor é conferido (imagem, tag git, versão, horas, partes) e o que vai à fila é a estrutura re-serializada | `web/pedidos.go` | Teste `TestPedidosDeJob` (20 casos: `rm -rf`, `--upload-pack`, `../`, `-v /:/host`, campo extra…). `worker/tipos_test.go` confere que cada tipo existe no worker. O worker valida de novo |
| 11 | Web sem Docker: o container `web` só está na rede `web`, sem socket e sem rota para o proxy | `compose.yaml` | Ao vivo: no container `web`, `/var/run/docker.sock` não existe e `wget http://proxy-docker:2375/_ping` falha. Roda como uid 1000, `read_only`, `cap_drop: ALL`, `no-new-privileges` |
| 12 | Imagem de acoplador só é usada depois de aprovada, e pelo digest: aprovar exige autoteste passando; o worker roda `sandbox.Comando{Digest: …}`; o proxy só aceita container com o rótulo `batedor.gerenciado=1` | `acoplador.Aprovar`, `worker`, `proxydocker` | Testes `TestAcopladoresPeloSite` (aprovar desativado → 409), `internal/acoplador` e `internal/proxydocker` (`TestCriacaoContainer`, `TestRecusadoNuncaChegaAoDocker`, `TestRotasForaDaLista`) |
| 13 | Segredos: token da web e da integração com 0600, criados com `O_EXCL`; o token do arauto nunca vai para banco, diário, log ou acoplador | `garantirSegredo`; `llm` | Teste `TestTokenCriadoComPermissao600`. O diário grava só mensagens, parâmetros e resposta (`llm/executor.go`) |
| 14 | Corpo da requisição limitado a 1 MiB; leitura de arquivo da rodada limitada (64 MiB no JSON, 512 KiB no PoC/saída exibidos, 2 MiB no corpo da chamada) | `envoltorio`, `lerJSONLimitado`, `corteTexto` | Leitura de código |

## O que fica fora

- **TLS**: o site escuta só no loopback do host (`127.0.0.1:${BATEDOR_PORTA_WEB}`). Expor além
  disso exige um proxy reverso com TLS na frente; o cookie ganha `Secure` quando a requisição
  chega por TLS.
- **Um usuário só**: não há papéis. Quem tem o token da web pode tudo o que o site oferece.

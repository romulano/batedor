# Template de acoplador

Ponto de partida para ensinar o Batedor uma linguagem ou um framework novo. O contrato completo está
em [`../CONTRATO.md`](../CONTRATO.md).

Do jeito que está, o template **já passa** no autoteste: só declara `manifesto` e `autoteste`, e os
outros comandos respondem "não implementado".

## Passo a passo

1. **Copie** esta pasta: `cp -r acopladores/template acopladores/<nome>`.
2. **Escolha a base** no `Dockerfile`:
   - uma imagem com o runtime de que seus comandos precisam;
   - para um framework, a imagem base da linguagem (`FROM batedor-base-php:1` para PHP), que traz
     o indexador.

   Troque o rótulo `batedor.acoplador.nome`.
3. **Preencha o manifesto** (`batedor/manifesto.json`): identidade, repositório, política de versões
   e caminhos da fonte. A tabela de campos está no CONTRATO §4.
4. **Implemente os comandos**, um executável por comando em `batedor/comandos/`, em qualquer
   linguagem. Declare cada um em `comandos` no manifesto. Um arquivo presente que não está declarado
   reprova o autoteste.
   - `indexar` e `alcance` ligam o mapa de leitura. O acoplador `php` já traz os dois para código
     PHP: um framework PHP só precisa do manifesto, como faz o `laravel`.
   - `preparar-lab`, `executar` e `servidor` (F4) ligam a comprovação.
5. **Escreva a amostra** (`batedor/amostra/`) e o `esperado.json`. O `autoteste` roda seus comandos
   sobre ela e copia o esperado para `/saida`; o Batedor compara.
6. **Construa localmente:** `docker build -t batedor-acoplador-<nome>:1 acopladores/<nome>`.
7. **Integre:** `batedor acoplador adicionar batedor-acoplador-<nome>:1`.
   - Se reprovar, a tabela diz exatamente o que falhou. Corrija, reconstrua e rode `adicionar` de
     novo (é um novo digest).
8. **Aprove:** `batedor acoplador aprovar <id>`.
9. **Confira o mapa** de uma tag conhecida, se declarou `indexar`/`alcance`:
   `batedor mapa --acoplador <nome> --tag <tag>`.

## O que há aqui

| caminho | o quê |
|---|---|
| `Dockerfile` | base, rótulos do contrato, entrypoint |
| `batedor/bin/acoplador` | despacho em `sh`: comando sem executável → código 3 |
| `batedor/comandos/manifesto` | imprime o manifesto |
| `batedor/comandos/autoteste` | verificações mínimas no formato do contrato |
| `batedor/manifesto.json` | manifesto mínimo válido (tipo `linguagem`) |
| `batedor/amostra/` | onde vai o código de amostra e o `esperado.json` |
| `batedor/prompts/` | blocos de prompt da caça, da comprovação e da reprodução (grupos e marcadores em [CONTRATO.md](../CONTRATO.md) §4.1) |
| `batedor/controle/` | PoC de controle positivo/negativo do lab (F4) |

## Regras de segurança que o Batedor impõe (não dependa do contrário)

- Sem rede, sem privilégio, raiz somente leitura e `/tmp` pequeno.
- `/alvo` é só leitura e não tem links simbólicos. Escreva só em `/saida`.
- Nunca há token, credencial ou banco no container.

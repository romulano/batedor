# Amostra do autoteste

Código pequeno, escrito para o autoteste, que exercita o que o acoplador declara: a fonte que o
`alcance` lê, classes com herança, um sink de cada impacto, um arquivo que o índice deve ignorar.
O Batedor indexa esta pasta (pelo comando `autoteste`) e compara com `esperado.json`.

`esperado.json` (todos os campos opcionais; o que estiver presente é conferido):

| campo | o que confere |
|---|---|
| `esqueleto_arquivos`, `indice_arquivos` | quantos arquivos em cada saída |
| `ausentes_do_indice` | arquivos que o índice tem de ignorar |
| `simbolos_presentes` | FQNs de símbolos que têm de existir |
| `chamadas_presentes` | `[{"de":..., "para":...}]` que têm de existir |
| `alcance` | `{"arquivo": "nivel"}` depois da herança (calculada pelo Batedor) |
| `sinais`, `sinks` | `{"arquivo": ["nome", ...]}` |
| `so_contrato`, `abstratas` | listas de arquivos |
| `extends`, `traits`, `metodos_publicos` | `{"arquivo": [...]}` |

Exemplo completo: `acopladores/laravel/batedor/amostra/`.

# PoC de controle (F4)

Dois PoCs que o autoteste roda no lab do acoplador (comando `executar`):

- `positivo`: tem de imprimir o marcador de efeito (prova que o lab e o harness funcionam);
- `negativo`: tem de ficar quieto (prova que o marcador não aparece por acaso).

E um caso de harness quebrado (PoC que não carrega), que o Batedor tem de classificar como erro de
harness e não como "não reproduziu".

# Template de acoplador — contrato v1 (veja ../CONTRATO.md).
#
# Copie esta pasta, troque NOME nos rótulos e no manifesto, implemente os comandos em
# batedor/comandos/ e construa LOCALMENTE (o Batedor nunca baixa imagem de acoplador):
#
#   docker build -t batedor-acoplador-NOME:1 acopladores/NOME
#   batedor acoplador adicionar batedor-acoplador-NOME:1
#
# A base pode ser qualquer imagem que tenha o runtime de que seus comandos precisam (php:8.4-cli,
# python:3.13-slim, node:24-slim...). Para um framework, parta da imagem base da linguagem
# (ex.: FROM batedor-base-php:1) e herde o indexador dela.
FROM alpine:3.23

# Os dois rótulos são obrigatórios: o Batedor recusa imagem sem contrato e confere o nome com o
# manifesto.
LABEL batedor.acoplador.contrato="1" \
      batedor.acoplador.nome="exemplo"

COPY batedor/ /batedor/
RUN chmod 0755 /batedor/bin/acoplador /batedor/comandos/*

# O Batedor roda: <imagem> <comando> [argumentos], sem rede, com /alvo (só leitura) e /saida
# montados, usuário sem privilégio, raiz somente leitura e /tmp em tmpfs. Não dependa de escrever
# fora de /saida e /tmp.
ENTRYPOINT ["/batedor/bin/acoplador"]

# Base PHP (batedor-base-php:1) — NÃO é acoplador para integrar: é a imagem de onde saem o php
# (acopladores/php-src, o interpretador em C) e os frameworks PHP (laravel). Traz o runtime PHP, o
# nikic/PHP-Parser e a biblioteca do contrato v1 (indexador, esqueleto, alcance declarativo e lab
# de projeto composer). O rótulo e o manifesto ficam por herança: cada acoplador troca os dois.
FROM composer:2 AS parser
WORKDIR /parser
COPY composer.json ./
RUN composer install --no-dev --no-interaction --no-progress --optimize-autoloader

# PHP 8.4, não 8.3: o Laravel 13 declara `^8.3`, mas dependências dele (symfony/http-foundation)
# exigem >= 8.4.1 — medido no antigo em 24/11/2026 (todo PoC morria com erro de sintaxe no vendor).
FROM php:8.4-cli
LABEL batedor.acoplador.contrato="1" \
      batedor.acoplador.nome="php"

# Lab: o composer (phar) e o que ele usa para baixar pacotes no `preparar-lab` (única etapa com rede).
COPY --from=parser /usr/bin/composer /usr/local/bin/composer

# Catálogo de extensões do LAB SOB MEDIDA, compiladas AQUI e DESLIGADAS: o lab padrão é o PHP da
# imagem e nada mais; o pedido aprovado liga cada uma com `-d extension=` na hora de rodar o PoC.
# Assim nada é compilado nem baixado durante uma rodada (o proxy do Docker nem tem rota de build).
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends git unzip; \
    salvos="$(apt-mark showmanual)"; \
    apt-get install -y --no-install-recommends \
        libmemcached-dev zlib1g-dev libssl-dev libpq-dev libicu-dev libzip-dev libpng-dev $PHPIZE_DEPS; \
    ls /usr/local/etc/php/conf.d/ > /tmp/ini-base; \
    docker-php-ext-install -j"$(nproc)" pdo_mysql pdo_pgsql bcmath intl pcntl sockets zip gd exif; \
    yes '' | pecl install -o -f redis-6.1.0 igbinary-3.2.16 apcu-5.1.24 memcached-3.3.0; \
    for f in /usr/local/etc/php/conf.d/*.ini; do \
        grep -qx "$(basename "$f")" /tmp/ini-base || rm -f "$f"; \
    done; \
    rm -rf /tmp/pear /tmp/ini-base; \
    apt-mark auto '.*' > /dev/null; \
    apt-mark manual $salvos > /dev/null; \
    find /usr/local/lib/php/extensions -type f -name '*.so' -exec ldd '{}' ';' \
        | awk '/=>/ { so = $(NF-1); if (index(so, "/usr/local/") == 1) next; gsub("^/(usr/)?", "", so); print so }' \
        | sort -u | xargs -r dpkg-query --search | cut -d: -f1 | sort -u | xargs -r apt-mark manual; \
    apt-get purge -y --auto-remove -o APT::AutoRemove::RecommendsImportant=false; \
    rm -rf /var/lib/apt/lists/*; \
    for e in pdo_mysql pdo_pgsql bcmath intl pcntl sockets zip gd exif redis igbinary apcu memcached; do \
        php -d extension=$e -r "exit(extension_loaded('$e') ? 0 : 1);" || { echo "extensão $e não carrega"; exit 1; }; \
    done; \
    php -m | grep -qix redis && { echo "redis não devia estar ligada por padrão"; exit 1; } || true

COPY --from=parser /parser/vendor /batedor/parser/vendor
COPY batedor/ /batedor/
RUN chmod 755 /batedor/bin/acoplador && php -l /batedor/lib/comum.php >/dev/null
ENTRYPOINT ["/batedor/bin/acoplador"]

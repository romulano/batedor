# Acoplador php (linguagem): audita o próprio PHP, o php-src em C. Herda da base PHP o runtime
# que roda os comandos (o indexador de C é escrito em PHP) e acrescenta o que o lab precisa para
# COMPILAR a tag em duas variantes — asan (debug + AddressSanitizer + UBSan, onde o PoC roda e o
# sanitizer mede o efeito) e padrao (release, para confirmar que o efeito não é artefato do debug).
# Nada é compilado durante a caça: o preparar-lab compila uma vez por tag e o lab fica em cache.
ARG BASE=batedor-base-php:1
FROM ${BASE} AS ferramentas
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends gcc g++ make autoconf bison re2c pkg-config file xz-utils \
        libc6-dev libxml2-dev libsqlite3-dev zlib1g-dev libssl-dev; \
    rm -rf /var/lib/apt/lists/*

# Lab da AMOSTRA (autoteste sem rede): um PHP asan compilado aqui, com o MESMO script das tags.
FROM ferramentas AS amostra
ARG PHP_AMOSTRA=8.6.1
ARG PHP_AMOSTRA_SHA256=0f10e14e6ba8727db99623ec63f71db63f7057bb64553b6da5b6332673cb95dd
ADD https://www.php.net/distributions/php-${PHP_AMOSTRA}.tar.xz /tmp/php.tar.xz
COPY batedor/lib/compilar.sh /usr/local/bin/compilar-php
RUN set -eux; \
    if [ -n "$PHP_AMOSTRA_SHA256" ]; then echo "$PHP_AMOSTRA_SHA256  /tmp/php.tar.xz" | sha256sum -c -; fi; \
    mkdir /tmp/fonte; tar -xJf /tmp/php.tar.xz -C /tmp/fonte --strip-components=1; \
    BATEDOR_JOBS="$(nproc)" compilar-php /tmp/fonte asan /opt/amostra; \
    /opt/amostra/app/asan/bin/php -v

FROM ferramentas
LABEL batedor.acoplador.contrato="1" \
      batedor.acoplador.nome="php"
COPY --from=amostra /opt/amostra/app /batedor/lab-amostra/app
COPY batedor/ /batedor/
RUN chmod 755 /batedor/lib/compilar.sh && php -l /batedor/lib/c.php >/dev/null
ENTRYPOINT ["/batedor/bin/acoplador"]

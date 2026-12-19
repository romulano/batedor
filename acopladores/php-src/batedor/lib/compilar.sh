#!/bin/bash
# Compila UMA variante do php-src (asan | padrao) e instala em $RAIZ/app/<variante>.
#
#   compilar.sh FONTE VARIANTE RAIZ
#
# FONTE é uma cópia GRAVÁVEL do código da tag. O prefixo é /app/<variante>: é onde o lab é
# montado na hora de rodar o PoC, então extension_dir e afins já apontam para o lugar certo.
# As extensões são as mesmas nas duas variantes; cada opção só entra se o configure da tag a
# conhece (o conjunto muda entre 8.0 e 8.6). Usado pelo preparar-lab e pelo build da imagem
# (lab da amostra): o lab do autoteste e o das tags reais saem do mesmo script.
set -euo pipefail
fonte=$1
variante=$2
raiz=$3
jobs=${BATEDOR_JOBS:-2}
cd "$fonte"
if [ ! -x ./configure ]; then
    ./buildconf --force >/dev/null
fi
ajuda=$(./configure --help)
conhece() { grep -Eq -- "--(enable|disable|with|without)-$1([^a-z0-9_-]|$)" <<<"$ajuda"; }

opcoes=(--prefix="/app/$variante" --with-config-file-path="/app/$variante/etc" --disable-all --enable-cli
        --disable-cgi --disable-phpdbg --without-pear)
# extensões do lab: o núcleo (standard, date, pcre, hash, json, random, reflection, spl e, nas
# versões novas, uri/lexbor/opcache) vem sempre; estas são as que costumam vir ligadas numa
# instalação comum e que um script alcança sem serviço externo.
for o in zend-test=shared ctype filter tokenizer session phar bcmath calendar exif mbstring dom xml simplexml \
         xmlreader xmlwriter libxml sqlite3 pdo pdo-sqlite zlib sockets posix openssl soap iconv opcache; do
    nome=${o%%=*}
    if conhece "$nome"; then
        case $nome in
            libxml|sqlite3|pdo-sqlite|zlib|openssl|iconv) opcoes+=("--with-$o") ;;
            *) opcoes+=("--enable-$o") ;;
        esac
    fi
done
if conhece mbregex; then opcoes+=(--disable-mbregex); fi

case $variante in
    asan)
        opcoes+=(--enable-debug --enable-address-sanitizer --enable-undefined-sanitizer)
        export CFLAGS="-O1 -g -fno-omit-frame-pointer" CXXFLAGS="-O1 -g -fno-omit-frame-pointer"
        ;;
    padrao)
        export CFLAGS="-O2 -g" CXXFLAGS="-O2 -g"
        ;;
    *) echo "variante desconhecida: $variante" >&2; exit 2 ;;
esac

echo "== configure ($variante): ${opcoes[*]}"
./configure "${opcoes[@]}" > "/tmp/configure-$variante.log" 2>&1 || { tail -40 "/tmp/configure-$variante.log"; exit 1; }
echo "== make -j$jobs ($variante)"
make -j"$jobs" > "/tmp/make-$variante.log" 2>&1 || { tail -60 "/tmp/make-$variante.log"; exit 1; }
make install INSTALL_ROOT="$raiz" > "/tmp/install-$variante.log" 2>&1 || { tail -40 "/tmp/install-$variante.log"; exit 1; }
mkdir -p "$raiz/app/$variante/etc"
printf '%s\n' "${opcoes[@]}" > "$raiz/app/$variante/configure.txt"
make distclean > /dev/null 2>&1 || true
echo "== ok ($variante)"

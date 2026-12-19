<?php
// Carregado antes de todo PoC (auto_prepend_file). A ordem importa: o composer registra cada
// autoload com prepend, então o da TAG, carregado por último, fica na frente — classe que exista
// nos dois lugares vem sempre de /app/vendor, o framework sob teste.
if (is_file('/lab/vendor/autoload.php')) {
    require_once '/lab/vendor/autoload.php';
}
if (is_file('/app/vendor/autoload.php')) {
    require_once '/app/vendor/autoload.php';
}

#include "php.h"
#include "ext/standard/php_var.h"

PHPAPI int php_var_unserialize(zval *rval, const unsigned char **p, const unsigned char *max, php_unserialize_data_t *var_hash)
{
	return php_var_unserialize_internal(rval, p, max, var_hash);
}

PHP_FUNCTION(unserialize)
{
	php_unserialize_with_options(return_value, buf, buf_len, options, "unserialize");
	php_var_unserialize(return_value, &p, max, NULL);
}

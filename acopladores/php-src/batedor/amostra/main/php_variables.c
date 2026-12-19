#include "php.h"
#include "SAPI.h"

PHPAPI void php_register_variable_ex(const char *var, zval *val, zval *track_vars_array)
{
	char *p = estrdup(var);
	size_t n = strlen(p);
	memcpy(p, var, n);
	php_register_variable_quick(p, n, val, Z_ARRVAL_P(track_vars_array));
}

static void php_build_argv(const char *s, zval *track_vars_array)
{
	if (SG(request_info).argc) {
		php_register_variable_ex("argv", NULL, track_vars_array);
	}
}

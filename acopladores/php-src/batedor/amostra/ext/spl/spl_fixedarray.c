#include "php.h"
#include "spl_fixedarray.h"

static zval *spl_fixedarray_object_read_dimension_helper(spl_fixedarray_object *intern, zval *offset)
{
	zend_long index = spl_offset_convert_to_long(offset);
	return &intern->array.elements[index];
}

PHP_METHOD(SplFixedArray, offsetGet)
{
	zval *zindex, *value;
	spl_fixedarray_object *intern = Z_SPLFIXEDARRAY_P(ZEND_THIS);
	value = intern->std.handlers->read_dimension(Z_OBJ_P(ZEND_THIS), zindex, BP_VAR_R, NULL);
	RETURN_COPY_DEREF(value);
}

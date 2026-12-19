/* só protótipos: um "contrato" no sentido do mapa */
#ifndef ZEND_TYPES_H
#define ZEND_TYPES_H
typedef struct _zend_string zend_string;
ZEND_API zval* ZEND_FASTCALL zend_hash_find(const HashTable *ht, zend_string *key);
ZEND_API void ZEND_FASTCALL zend_hash_destroy(HashTable *ht);
#endif

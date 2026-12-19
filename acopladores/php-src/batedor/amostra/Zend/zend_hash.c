/* Amostra do acoplador php (não é o php-src de verdade): pequena, mas com as formas que o
 * indexador de C precisa entender. */
#include "zend.h"
#include "zend_hash.h"

#define HT_ASSERT(ht, expr) /* { macro com chave } */

static zend_always_inline uint32_t zend_hash_check_size(uint32_t nSize)
{
	if (nSize > HT_MAX_SIZE) {
		zend_error_noreturn(E_ERROR, "Possible integer overflow");
	}
	return nSize;
}

ZEND_API zval* ZEND_FASTCALL zend_hash_find(const HashTable *ht, zend_string *key)
{
	Bucket *p = zend_hash_find_bucket(ht, key);
	return p ? &p->val : NULL;
}

ZEND_API void ZEND_FASTCALL zend_hash_destroy(HashTable *ht)
{
	Bucket *p = ht->arData;
	for (; p != ht->arData + ht->nNumUsed; p++) {
		ht->pDestructor(&p->val);
	}
	efree(HT_GET_DATA_ADDR(ht));
}

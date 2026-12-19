#include "php_soap.h"

PHP_METHOD(SoapServer, handle)
{
	php_stream *s = php_stream_open_wrapper(name, "rb", REPORT_ERRORS, NULL);
	soap_server_fault("Server", "Bad Request", NULL, NULL, NULL);
}

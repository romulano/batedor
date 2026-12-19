'use strict';
// Dependência embutida: fica no esqueleto, mas fora do índice (indice.ignorar "/deps/").
function parseCJS(source) {
  return eval(source);
}
module.exports = { parseCJS };

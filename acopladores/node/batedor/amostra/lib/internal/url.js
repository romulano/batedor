'use strict';

const { toPathIfFileURL } = require('internal/url_util');

class URL {
  #context;

  constructor(input, base = undefined) {
    this.#context = { href: String(input), base };
  }

  get href() {
    return this.#context.href;
  }

  toString() {
    return this.href;
  }
}

class FileURL extends URL {
  static canParse(input) {
    return String(input).startsWith('file:');
  }
}

function fileURLToPath(path) {
  return toPathIfFileURL(path);
}

module.exports = {
  URL,
  FileURL,
  fileURLToPath,
  pathToFileURL(filepath, options) {
    return new URL('file://' + filepath, options);
  },
};

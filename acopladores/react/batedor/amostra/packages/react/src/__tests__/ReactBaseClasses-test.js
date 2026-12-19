'use strict';
// __tests__: entra no esqueleto (o contrato pede todo arquivo do fonte), mas fica fora do índice.
let React;
describe('Component', () => {
  beforeEach(() => {
    React = require('react');
  });
  it('tem setState', () => {
    expect(typeof React.Component.prototype.setState).toBe('function');
  });
});

// Minimal rendered DOM fixture for the platform snapshot tests.
export class Element {
  constructor(text = '', children = []) {
    this.innerText = text;
    this.children = children;
    this.childNodes = children;
    this.isConnected = true;
    this.style = { display: 'block', visibility: 'visible', opacity: '1' };
    this.rect = { width: 100, height: 20 };
    this.nodeType = 1;
    this.tagName = 'DIV';
    this.queries = new Map();
    for (const child of children) child.parentElement = this;
  }
  querySelectorAll(selector) { return this.queries.get(selector) || []; }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  getBoundingClientRect() { return this.rect; }
  set(selector, ...nodes) { this.queries.set(selector, nodes); return this; }
}

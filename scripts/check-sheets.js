#!/usr/bin/env node
// Executes the sheet code with in-memory cells and real HTTP requests.
'use strict';

const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const {randomUUID} = require('node:crypto');
const {readFileSync} = require('node:fs');
const {join} = require('node:path');
const vm = require('node:vm');
const gateway = (process.env.API_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const properties = new Map([
  ['CASHCRAFT_API_URL', 'https://old-sheet-test.example'],
  ['CASHCRAFT_JWT', 'old-token'],
]);
let enteredURL = 'https://wrong-sheet-test.example';
const messages = [];

function createBook() {
  const sheets = new Map();
  const book = {getSpreadsheetTimeZone: () => 'Europe/Moscow', getSheetByName: (name) => sheets.get(name)};
  for (const name of ['Бюджеты', 'Расходы', 'Отчёт']) {
    const cells = new Map();
    const sheet = {
      getName: () => name,
      getParent: () => book,
      getLastRow: () => 7,
      getRange(row, col, height = 1, width = 1) {
        if (typeof row === 'string') {
          col = row.charCodeAt(0) - 64;
          row = Number(row.slice(1));
        }
        const range = {
          getRow: () => row,
          getColumn: () => col,
          getNumRows: () => height,
          getNumColumns: () => width,
          getSheet: () => sheet,
          getValue: () => cells.get(row + ':' + col) ?? '',
          setValue(value) { cells.set(row + ':' + col, value); return range; },
          setNumberFormat() { return range; },
          getValues() {
            return Array.from({length: height}, (_, r) =>
              Array.from({length: width}, (_, c) => cells.get((row + r) + ':' + (col + c)) ?? ''));
          },
          setValues(values) {
            values.forEach((record, r) => record.forEach((value, c) =>
              cells.set((row + r) + ':' + (col + c), value)));
            return range;
          },
        };
        return range;
      },
    };
    sheets.set(name, sheet);
  }
  return book;
}

const book = createBook();
let dropExpenseResponse = true;
const mock = {
  SpreadsheetApp: {
    getActive: () => book,
    flush() {},
    getUi: () => ({
      Button: {OK: 'OK'},
      ButtonSet: {OK_CANCEL: 'OK_CANCEL'},
      prompt: () => ({getSelectedButton: () => 'OK', getResponseText: () => enteredURL}),
      alert: (message) => messages.push(message),
    }),
  },
  PropertiesService: {getUserProperties: () => ({
    getProperty: (name) => properties.get(name),
    setProperty: (name, value) => properties.set(name, value),
    deleteProperty: (name) => properties.delete(name),
  })},
  Utilities: {getUuid: randomUUID},
  LockService: {getDocumentLock: () => ({tryLock: () => true, waitLock() {}, releaseLock() {}})},
  UrlFetchApp: {fetch(url, request) {
    if (url === 'https://wrong-sheet-test.example/ping') {
      return {getResponseCode: () => 200, getContentText: () => '<html>Wrong service</html>'};
    }
    const path = new URL(url).pathname + new URL(url).search;
    const args = ['--silent', '--show-error', '--max-time', '10', '--write-out', '\n%{http_code}',
      '--request', (request.method || 'get').toUpperCase(), gateway + path];
    for (const [key, value] of Object.entries(request.headers || {})) args.push('-H', key + ': ' + value);
    if (request.payload) args.push('-H', 'Content-Type: ' + request.contentType, '--data-binary', request.payload);
    const raw = execFileSync('curl', args, {encoding: 'utf8'});
    const split = raw.lastIndexOf('\n');
    const status = Number(raw.slice(split + 1));
    if (dropExpenseResponse && path === '/api/transactions' && status === 201) {
      dropExpenseResponse = false;
      throw new Error('simulated lost response');
    }
    return {getResponseCode: () => status, getContentText: () => raw.slice(0, split)};
  }},
};
vm.createContext(mock);
vm.runInContext(readFileSync(join(__dirname, '..', 'sheets', 'Code.gs'), 'utf8'), mock);
mock.configureCashcraft();
assert.match(messages.pop(), /не вернул pong/);
assert.equal(properties.get('CASHCRAFT_API_URL'), 'https://old-sheet-test.example');
assert.equal(properties.get('CASHCRAFT_JWT'), 'old-token');
enteredURL = 'https://sheet-test.example';
mock.configureCashcraft();
assert.equal(messages.pop(), 'Gateway доступен.');
assert.equal(properties.get('CASHCRAFT_API_URL'), enteredURL);
assert.equal(properties.has('CASHCRAFT_JWT'), false);
console.log('Адрес Gateway сохраняется только после ответа pong.');
mock.signInCashcraft('sheet-' + randomUUID() + '@example.test', 'test-' + randomUUID(), true);

function submit(sheet, flag) {
  const range = sheet.getRange(2, flag);
  range.setValue(true);
  mock.sendCashcraftRow({range, value: 'TRUE'});
}
const budgets = book.getSheetByName('Бюджеты');
budgets.getRange(2, 1, 1, 3).setValues([['2026-12', 'Транспорт', 3000]]);
submit(budgets, 4);
assert.equal(budgets.getRange('E2').getValue(), 'Бюджет сохранён');
console.log('Лист «Бюджеты» → флажок отправил лимит 3000.00 ₽.');

const entries = book.getSheetByName('Расходы');
entries.getRange(2, 1, 1, 4).setValues([['2026-12-01', 'Транспорт', 2240, 'Проездной']]);
submit(entries, 5);
assert.match(entries.getRange('H2').getValue(), /Gateway недоступен/);
const operation = entries.getRange('F2').getValue();
submit(entries, 5);
assert.equal(entries.getRange('F2').getValue(), operation);
assert.match(entries.getRange('G2').getValue(), /^[0-9]+$/);
assert.equal(entries.getRange('H2').getValue(), 'Принято');
console.log('Лист «Расходы» → после потери ответа повтор использовал тот же ключ и получил ID.');

const report = book.getSheetByName('Отчёт');
report.getRange('B2').setValue('2026-12-01');
report.getRange('B3').setValue('2026-12-31');
mock.refreshCashcraftReport();
assert.deepEqual(messages, []);
assert.equal(report.getRange('B5').getValue(), 2240);
assert.deepEqual(report.getRange(8, 1, 1, 4).getValues(), [['Транспорт', 2240, 3000, 760]]);
console.log('Лист «Отчёт» → итог 2240.00 ₽, остаток 760.00 ₽.');

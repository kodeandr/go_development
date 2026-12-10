const CASHCRAFT = {
  budgets: 'Бюджеты',
  expenses: 'Расходы',
  report: 'Отчёт',
  url: 'CASHCRAFT_API_URL',
  token: 'CASHCRAFT_JWT',
};

function onOpen() {
  SpreadsheetApp.getUi().createMenu('Cashcraft')
    .addItem('Подготовить листы', 'initializeCashcraft')
    .addItem('Указать адрес API', 'configureCashcraft')
    .addItem('Войти / зарегистрироваться', 'showCashcraftLogin')
    .addItem('Установить триггер отправки', 'installCashcraftTrigger')
    .addItem('Обновить отчёт', 'refreshCashcraftReport')
    .addToUi();
}

function initializeCashcraft() {
  const book = SpreadsheetApp.getActive();
  const plans = [
    [CASHCRAFT.budgets, ['Месяц', 'Категория', 'Лимит', 'Отправить', 'Статус', 'ID заявки'], 4],
    [CASHCRAFT.expenses, ['Дата', 'Категория', 'Сумма', 'Описание', 'Отправить', 'ID заявки', 'ID расхода', 'Статус'], 5],
  ];
  plans.forEach(([name, headers, flag]) => {
    const sheet = book.getSheetByName(name) || book.insertSheet(name);
    sheet.getRange(1, 1, 1, headers.length).setValues([headers]).setFontWeight('bold');
    sheet.setFrozenRows(1);
    const checkboxes = SpreadsheetApp.newDataValidation().requireCheckbox().build();
    sheet.getRange(2, flag, sheet.getMaxRows() - 1, 1).setDataValidation(checkboxes);
  });
  book.getSheetByName(CASHCRAFT.budgets).getRange('F:F').setNumberFormat('@');
  book.getSheetByName(CASHCRAFT.expenses).getRange('F:G').setNumberFormat('@');
  const report = book.getSheetByName(CASHCRAFT.report) || book.insertSheet(CASHCRAFT.report);
  report.getRange('A2:A3').setValues([['Начало периода'], ['Конец периода']]);
  report.getRange('A5').setValue('Всего расходов');
  report.getRange(7, 1, 1, 5).setValues([reportHeaders_()]).setFontWeight('bold');
}

function configureCashcraft() {
  const ui = SpreadsheetApp.getUi();
  const result = ui.prompt('Адрес Cashcraft', 'Введите публичный HTTPS-адрес Gateway.', ui.ButtonSet.OK_CANCEL);
  if (result.getSelectedButton() !== ui.Button.OK) return;
  const url = result.getResponseText().trim().replace(/\/+$/, '');
  if (!/^https:\/\/[A-Za-z0-9.-]+(?::[0-9]+)?$/.test(url)) {
    ui.alert('Укажите HTTPS-адрес без пути, например https://finance.example.com');
    return;
  }
  let response;
  try {
    response = UrlFetchApp.fetch(url + '/ping', {muteHttpExceptions: true, followRedirects: false});
  } catch (err) {
    ui.alert('Gateway недоступен. Проверьте запуск Docker Compose и туннеля.');
    return;
  }
  if (response.getResponseCode() !== 200 || response.getContentText().trim() !== 'pong') {
    ui.alert('По этому адресу Gateway не вернул pong. Проверьте адрес и порт туннеля.');
    return;
  }
  const props = PropertiesService.getUserProperties();
  if (props.getProperty(CASHCRAFT.url) !== url) props.deleteProperty(CASHCRAFT.token);
  props.setProperty(CASHCRAFT.url, url);
  ui.alert('Gateway доступен.');
}

function showCashcraftLogin() {
  SpreadsheetApp.getUi().showModalDialog(HtmlService.createHtmlOutputFromFile('Login').setWidth(350).setHeight(260), 'Вход в Cashcraft');
}

function signInCashcraft(email, password, register) {
  const credentials = {email, password};
  if (register) cashcraftRequest_('/api/auth/register', 'post', credentials, '', true);
  const response = cashcraftRequest_('/api/auth/login', 'post', credentials, '', true);
  PropertiesService.getUserProperties().setProperty(CASHCRAFT.token, response.access_token);
  return 'Вход выполнен.';
}

function installCashcraftTrigger() {
  const book = SpreadsheetApp.getActive();
  for (const trigger of ScriptApp.getProjectTriggers()) {
    if (trigger.getHandlerFunction() === 'sendCashcraftRow' && trigger.getTriggerSourceId() === book.getId()) {
      ScriptApp.deleteTrigger(trigger);
    }
  }
  ScriptApp.newTrigger('sendCashcraftRow').forSpreadsheet(book).onEdit().create();
  book.toast('Можно отправлять строки через флажок.');
}

function sendCashcraftRow(event) {
  if (!event || !event.range || event.value !== 'TRUE') return;
  const range = event.range;
  const sheet = range.getSheet();
  const name = sheet.getName();
  const spending = name === CASHCRAFT.expenses;
  if (!spending && name !== CASHCRAFT.budgets) return;
  if (range.getRow() < 2 || range.getNumRows() !== 1 || range.getNumColumns() !== 1 ||
      range.getColumn() !== (spending ? 5 : 4)) return;

  const row = range.getRow();
  const keyCell = sheet.getRange(row, 6);
  const statusCell = sheet.getRange(row, spending ? 8 : 5);
  const lock = LockService.getDocumentLock();
  if (!lock.tryLock(5000)) return;
  let snapshot;
  let key;
  try {
    if (range.getValue() !== true) return;
    range.setValue(false);
    if (spending && sheet.getRange(row, 7).getValue()) {
      statusCell.setValue('Расход уже отправлен. Для новой покупки добавьте строку.');
      return;
    }
    snapshot = sheet.getRange(row, 1, 1, spending ? 4 : 3).getValues()[0];
    key = String(keyCell.getValue() || Utilities.getUuid());
    keyCell.setValue(key);
    statusCell.setValue('Отправляется…');
    SpreadsheetApp.flush();
  } finally {
    lock.releaseLock();
  }

  const zone = sheet.getParent().getSpreadsheetTimeZone();
  let state;
  let expenseId;
  try {
    const category = String(snapshot[1]).trim();
    const value = decimalCell_(snapshot[2]);
    if (spending) {
      const item = {date: dateCell_(snapshot[0], zone, 'yyyy-MM-dd'), category, amount: value, description: String(snapshot[3])};
      const saved = cashcraftRequest_('/api/transactions', 'post', item, key);
      expenseId = String(saved.id);
      state = 'Принято';
    } else {
      const budget = {month: dateCell_(snapshot[0], zone, 'yyyy-MM'), category, limit: value};
      cashcraftRequest_('/api/budgets', 'post', budget);
      state = 'Бюджет сохранён';
    }
  } catch (err) {
    state = 'Ошибка: ' + err.message;
  }

  lock.waitLock(5000);
  try {
    if (keyCell.getValue() === key) {
      if (expenseId) sheet.getRange(row, 7).setValue(expenseId);
      statusCell.setValue(state);
    }
  } finally {
    lock.releaseLock();
  }
}

function refreshCashcraftReport() {
  const book = SpreadsheetApp.getActive();
  const sheet = book.getSheetByName(CASHCRAFT.report);
  if (!sheet) throw new Error('Сначала подготовьте листы.');
  try {
    const zone = book.getSpreadsheetTimeZone();
    const from = dateCell_(sheet.getRange('B2').getValue(), zone, 'yyyy-MM-dd');
    const to = dateCell_(sheet.getRange('B3').getValue(), zone, 'yyyy-MM-dd');
    const data = cashcraftRequest_('/api/reports/summary?from=' + from + '&to=' + to, 'get');
    sheet.getRange('B5').setValue(Number(data.total)).setNumberFormat('0.00');
    sheet.getRange('A6').setValue('Месяцы бюджета: ' + data.months.join(', '));
    if (sheet.getLastRow() > 7) sheet.getRange(8, 1, sheet.getLastRow() - 7, 5).clearContent();
    const rows = data.categories.map(item => [
      sheetText_(item.category),
      Number(item.spent),
      item.limit === null ? '' : Number(item.limit),
      item.remaining === null ? '' : Number(item.remaining),
      item.used_percent === null ? '' : item.used_percent / 100,
    ]);
    if (rows.length) {
      sheet.getRange(8, 1, rows.length, 5).setValues(rows);
      sheet.getRange(8, 2, rows.length, 3).setNumberFormat('0.00');
      sheet.getRange(8, 5, rows.length, 1).setNumberFormat('0.00%');
    }
  } catch (err) {
    SpreadsheetApp.getUi().alert(err.message);
  }
}

function reportHeaders_() {
  return ['Категория', 'Потрачено', 'Месячные лимиты', 'Остаток', 'Доля лимитов за выбранные даты'];
}

function sheetText_(value) {
  return /^[=+\-@]/.test(value) ? "'" + value : value;
}

function dateCell_(value, zone, format) {
  if (value instanceof Date && !Number.isNaN(value.getTime())) return Utilities.formatDate(value, zone, format);
  const text = String(value).trim();
  const pattern = format === 'yyyy-MM' ? /^\d{4}-\d{2}$/ : /^\d{4}-\d{2}-\d{2}$/;
  if (!pattern.test(text)) throw new Error('Введите дату в формате ' + format + '.');
  return text;
}

function decimalCell_(value) {
  const text = String(value).trim().replace(',', '.');
  if (!/^\d+(\.\d{1,2})?$/.test(text) || Number(text) <= 0) {
    throw new Error('Сумма должна быть положительной с точностью до двух знаков.');
  }
  return text;
}

function cashcraftRequest_(path, method, body, key, anonymous) {
  const props = PropertiesService.getUserProperties();
  const base = props.getProperty(CASHCRAFT.url);
  if (!base) throw new Error('Укажите адрес API в меню Cashcraft.');
  const headers = {};
  if (!anonymous) {
    const token = props.getProperty(CASHCRAFT.token);
    if (!token) throw new Error('Войдите через меню Cashcraft.');
    headers.Authorization = 'Bearer ' + token;
  }
  if (key) headers['Idempotency-Key'] = key;
  const options = {method, headers, muteHttpExceptions: true, followRedirects: false};
  if (body !== undefined) {
    options.contentType = 'application/json';
    options.payload = JSON.stringify(body);
  }
  let response;
  try {
    response = UrlFetchApp.fetch(base + path, options);
  } catch (err) {
    throw new Error('Gateway недоступен. Повторите отправку этой же строки.');
  }
  const status = response.getResponseCode();
  let data = {};
  try { data = JSON.parse(response.getContentText()); } catch (err) {}
  if (status === 401 && !anonymous) {
    props.deleteProperty(CASHCRAFT.token);
    throw new Error('Войдите повторно.');
  }
  if (status < 200 || status >= 300) {
    const detail = data.error || {};
    const rest = detail.remaining === undefined ? '' : ' Остаток: ' + detail.remaining + ' ₽.';
    throw new Error((detail.message || 'Ответ Gateway ' + status) + rest);
  }
  return data;
}

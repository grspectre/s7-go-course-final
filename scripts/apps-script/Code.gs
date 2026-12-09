/**
 * «Система аналитики личных трат» — шаблон скрипта для Google Таблиц.
 *
 * Скрипт позволяет из Google Sheets:
 *   1) добавлять транзакции (лист «Транзакции»);
 *   2) задавать бюджеты (лист «Бюджеты»);
 *   3) выгружать сводный отчёт за период (лист «Отчёт»).
 *
 * Настройка:
 *   1. Откройте таблицу → Расширения → Apps Script.
 *   2. Вставьте этот файл.
 *   3. В меню «Настройки проекта» задайте скрипт-свойства:
 *        API_BASE_URL — например, https://your-gateway.example.com
 *        API_USER     — логин (AUTH_USER)
 *        API_PASSWORD — пароль (AUTH_PASSWORD)
 *   4. Перезагрузите таблицу: появится меню «Траты».
 */

/** Базовый адрес Gateway без завершающего слэша. */
function getApiBaseUrl_() {
  var url = PropertiesService.getScriptProperties().getProperty('API_BASE_URL');
  if (!url) {
    throw new Error('Не задано свойство API_BASE_URL');
  }
  return url.replace(/\/+$/, '');
}

/** Возвращает валидный JWT, кэшируя его между вызовами. */
function getToken() {
  var props = PropertiesService.getScriptProperties();
  var cached = props.getProperty('JWT_TOKEN');
  var expiresAt = Number(props.getProperty('JWT_EXPIRES_AT') || '0');
  if (cached && Date.now() < expiresAt) {
    return cached;
  }

  var user = props.getProperty('API_USER');
  var password = props.getProperty('API_PASSWORD');
  if (!user || !password) {
    throw new Error('Не заданы свойства API_USER и API_PASSWORD');
  }

  var response = UrlFetchApp.fetch(getApiBaseUrl_() + '/api/auth/login', {
    method: 'post',
    contentType: 'application/json',
    payload: JSON.stringify({ username: user, password: password }),
    muteHttpExceptions: true,
  });

  if (response.getResponseCode() !== 200) {
    throw new Error('Ошибка авторизации: ' + response.getContentText());
  }

  var token = JSON.parse(response.getContentText()).token;
  // Кэшируем на 50 минут (токен живёт 24 часа по умолчанию).
  props.setProperty('JWT_TOKEN', token);
  props.setProperty('JWT_EXPIRES_AT', String(Date.now() + 50 * 60 * 1000));
  return token;
}

/**
 * Универсальный запрос к API с JWT.
 * @param {string} method HTTP-метод.
 * @param {string} path Путь, например '/api/transactions'.
 * @param {Object=} body Тело запроса (для POST).
 * @return {Object} Разобранный JSON-ответ.
 */
function apiRequest_(method, path, body) {
  var options = {
    method: method.toLowerCase(),
    headers: { Authorization: 'Bearer ' + getToken() },
    muteHttpExceptions: true,
  };
  if (body !== undefined && body !== null) {
    options.contentType = 'application/json';
    options.payload = JSON.stringify(body);
  }

  var response = UrlFetchApp.fetch(getApiBaseUrl_() + path, options);
  var code = response.getResponseCode();
  var text = response.getContentText();

  if (code === 401) {
    // Токен мог истечь — сбрасываем кэш и повторяем один раз.
    PropertiesService.getScriptProperties().deleteProperty('JWT_TOKEN');
    options.headers.Authorization = 'Bearer ' + getToken();
    response = UrlFetchApp.fetch(getApiBaseUrl_() + path, options);
    code = response.getResponseCode();
    text = response.getContentText();
  }

  if (code < 200 || code >= 300) {
    throw new Error('API вернул ' + code + ': ' + text);
  }
  return text ? JSON.parse(text) : {};
}

/** Пункт меню: добавляет транзакции из листа «Транзакции». */
function addTransactionsFromSheet() {
  var sheet = SpreadsheetApp.getActiveSpreadsheet().getSheetByName('Транзакции');
  if (!sheet) {
    throw new Error('Лист «Транзакции» не найден');
  }

  // Ожидаемые колонки: A=Дата, B=Категория, C=Сумма, D=Описание, E=Статус.
  var lastRow = sheet.getLastRow();
  if (lastRow < 2) {
    SpreadsheetApp.getUi().alert('Нет данных для импорта');
    return;
  }

  var values = sheet.getRange(2, 1, lastRow - 1, 5).getValues();
  var transactions = [];
  var pendingRows = [];
  for (var i = 0; i < values.length; i++) {
    var row = values[i];
    var status = String(row[4] || '').trim();
    // Уже отправленные строки пропускаем, чтобы не дублировать транзакции.
    if (status === 'отправлено') {
      continue;
    }
    if (!row[1] && !row[2]) {
      continue; // пустая строка
    }
    transactions.push({
      date: formatDate_(row[0]),
      category: String(row[1] || '').trim(),
      amount: Number(row[2]),
      description: String(row[3] || '').trim(),
    });
    pendingRows.push(i + 2); // номер строки на листе
  }

  if (!transactions.length) {
    SpreadsheetApp.getUi().alert('Нет новых строк для отправки');
    return;
  }

  // Отправляем пачкой на конкурентный эндпоинт: сервер пишет транзакции пулом
  // воркеров и возвращает ошибки с индексом элемента (нумерация с 1).
  var result = apiRequest_('POST', '/api/transactions/bulk', {
    transactions: transactions,
    workers: 4,
  });
  var importedCount = result.imported_count || 0;
  var failed = result.errors || [];

  // Отмечаем результат по строкам листа: элемент с номером j+1 попал в ошибки
  // (индексация запроса), значит соответствующая строка отклонена.
  var failedIndexes = {};
  for (var k = 0; k < failed.length; k++) {
    failedIndexes[Number(failed[k].index)] = true;
  }
  for (var j = 0; j < pendingRows.length; j++) {
    var ok = !failedIndexes[j + 1];
    sheet.getRange(pendingRows[j], 5).setValue(ok ? 'отправлено' : 'ошибка');
  }

  var message = 'Импортировано: ' + importedCount + '\nОшибок: ' + failed.length;
  if (failed.length) {
    var details = failed.slice(0, 5).map(function (e) {
      return '  строка ' + e.index + ': ' + e.message;
    });
    message += '\n\n' + details.join('\n');
  }
  SpreadsheetApp.getUi().alert(message);
}

/** Пункт меню: добавляет бюджеты из листа «Бюджеты». */
function setBudgetsFromSheet() {
  var sheet = SpreadsheetApp.getActiveSpreadsheet().getSheetByName('Бюджеты');
  if (!sheet) {
    throw new Error('Лист «Бюджеты» не найден');
  }

  var lastRow = sheet.getLastRow();
  if (lastRow < 2) {
    SpreadsheetApp.getUi().alert('Нет бюджетов для сохранения');
    return;
  }

  // Ожидаемые колонки: A=Категория, B=Лимит.
  var values = sheet.getRange(2, 1, lastRow - 1, 2).getValues();
  var saved = 0;
  var errors = [];
  for (var i = 0; i < values.length; i++) {
    var category = String(values[i][0] || '').trim();
    var limit = Number(values[i][1]);
    if (!category) {
      continue;
    }
    try {
      apiRequest_('POST', '/api/budgets', { category: category, limit: limit });
      saved++;
    } catch (e) {
      errors.push(category + ': ' + e.message);
    }
  }

  var message = 'Сохранено бюджетов: ' + saved;
  if (errors.length) {
    message += '\nОшибки:\n' + errors.join('\n');
  }
  SpreadsheetApp.getUi().alert(message);
}

/** Пункт меню: выгружает отчёт за период, указанный на листе «Отчёт». */
function loadReport() {
  var sheet = SpreadsheetApp.getActiveSpreadsheet().getSheetByName('Отчёт');
  if (!sheet) {
    throw new Error('Лист «Отчёт» не найден');
  }

  // B2 — начало периода, B3 — конец периода (формат даты или YYYY-MM-DD).
  var from = formatDate_(sheet.getRange('B2').getValue());
  var to = formatDate_(sheet.getRange('B3').getValue());
  if (!from || !to) {
    throw new Error('Заполните начало (B2) и конец (B3) периода на листе «Отчёт»');
  }

  var summary = apiRequest_('GET', '/api/reports/summary?from=' + from + '&to=' + to);

  // Заголовки листа «Отчёт» — строка 9, данные начинаются со строки 10.
  var headerRow = 9;
  var firstDataRow = headerRow + 1;

  // Очищаем прежние результаты и пишем новые.
  sheet.getRange(firstDataRow, 1, Math.max(sheet.getMaxRows() - firstDataRow + 1, 1), 5).clearContent();
  var rows = [];
  var byCategory = summary.by_category || [];
  for (var i = 0; i < byCategory.length; i++) {
    var item = byCategory[i];
    var hasLimit = Number(item.limit) > 0;
    rows.push([
      item.category,
      item.total,
      hasLimit ? item.limit : '',
      hasLimit ? Math.round(item.budget_usage_percent * 10) / 10 : '',
      hasLimit && item.over_budget ? 'ДА' : '',
    ]);
  }
  rows.push(['ИТОГО', summary.total, summary.total_limit || '', summary.budget_usage_percent || '', '']);

  sheet.getRange(firstDataRow, 1, rows.length, 5).setValues(rows);

  // Итоговые показатели в шапке.
  sheet.getRange('B5').setValue(summary.total);
  sheet.getRange('B6').setValue(summary.total_limit || 0);
  sheet.getRange('B7').setValue(Math.round((summary.budget_usage_percent || 0) * 10) / 10);

  // Условное форматирование: подсветка строк с превышением лимита.
  var dataRange = sheet.getRange(firstDataRow, 1, Math.max(rows.length, 1), 5);
  var rules = sheet.getConditionalFormatRules().filter(function (rule) {
    return !rule.getRanges().some(function (r) { return r.getRow() >= firstDataRow; });
  });
  rules.push(SpreadsheetApp.newConditionalFormatRule()
    .whenFormulaSatisfied('=$E' + firstDataRow + '="ДА"')
    .setBackground('#f4cccc')
    .setRanges([dataRange])
    .build());
  sheet.setConditionalFormatRules(rules);

  SpreadsheetApp.getUi().alert('Отчёт загружен: ' + from + ' — ' + to);
}

/** Выгружает все транзакции в CSV на лист «Экспорт». */
function exportTransactionsCsv() {
  var token = getToken();
  var response = UrlFetchApp.fetch(getApiBaseUrl_() + '/api/transactions/export', {
    method: 'get',
    headers: { Authorization: 'Bearer ' + token },
    muteHttpExceptions: true,
  });

  if (response.getResponseCode() !== 200) {
    throw new Error('Экспорт не удался: ' + response.getContentText());
  }

  var csv = response.getContentText();
  var spreadsheet = SpreadsheetApp.getActiveSpreadsheet();
  var sheet = spreadsheet.getSheetByName('Экспорт') || spreadsheet.insertSheet('Экспорт');
  sheet.clearContents();

  var parsed = Utilities.parseCsv(csv);
  if (parsed.length > 0) {
    sheet.getRange(1, 1, parsed.length, parsed[0].length).setValues(parsed);
  }
  SpreadsheetApp.getUi().alert('Экспортировано строк: ' + Math.max(parsed.length - 1, 0));
}

/**
 * Пункт меню: создаёт (или пересоздаёт) листы «Транзакции», «Бюджеты» и
 * «Отчёт» с готовыми заголовками, примером данных и условным форматированием.
 */
function setupSheets() {
  var spreadsheet = SpreadsheetApp.getActiveSpreadsheet();

  // Лист «Транзакции».
  var txSheet = getOrCreateSheet_(spreadsheet, 'Транзакции');
  txSheet.clear();
  txSheet.getRange(1, 1, 1, 5).setValues([['Дата', 'Категория', 'Сумма', 'Описание', 'Статус']]);
  txSheet.getRange(1, 1, 1, 5).setFontWeight('bold').setBackground('#e8f0fe');
  txSheet.setFrozenRows(1);
  txSheet.getRange('A2:A1000').setNumberFormat('yyyy-mm-dd');
  txSheet.setColumnWidths(1, 1, 110);
  txSheet.setColumnWidths(2, 1, 140);
  txSheet.setColumnWidths(4, 1, 240);
  txSheet.setColumnWidths(5, 1, 110);

  // Пример данных, чтобы демонстрация работала сразу.
  txSheet.getRange(2, 1, 2, 4).setValues([
    [new Date(), 'еда', 1200, 'Супермаркет'],
    [new Date(), 'транспорт', 350, 'Такси'],
  ]);

  // Лист «Бюджеты».
  var budgetSheet = getOrCreateSheet_(spreadsheet, 'Бюджеты');
  budgetSheet.clear();
  budgetSheet.getRange(1, 1, 1, 2).setValues([['Категория', 'Лимит']]);
  budgetSheet.getRange(1, 1, 1, 2).setFontWeight('bold').setBackground('#e8f0fe');
  budgetSheet.setFrozenRows(1);
  budgetSheet.getRange(2, 1, 2, 2).setValues([
    ['еда', 20000],
    ['транспорт', 5000],
  ]);
  budgetSheet.setColumnWidths(1, 1, 140);
  budgetSheet.setColumnWidths(2, 1, 120);

  // Лист «Отчёт».
  var reportSheet = getOrCreateSheet_(spreadsheet, 'Отчёт');
  reportSheet.clear();
  reportSheet.getRange('A1').setValue('Период отчёта').setFontWeight('bold');
  reportSheet.getRange('A2').setValue('С даты');
  reportSheet.getRange('B2').setValue(firstDayOfMonth_());
  reportSheet.getRange('A3').setValue('По дату');
  reportSheet.getRange('B3').setValue(new Date());
  reportSheet.getRange('B2:B3').setNumberFormat('yyyy-mm-dd');

  reportSheet.getRange('A5').setValue('Всего потрачено');
  reportSheet.getRange('A6').setValue('Общий лимит');
  reportSheet.getRange('A7').setValue('Выполнение бюджета, %');
  reportSheet.getRange('A5:A7').setFontWeight('bold');
  reportSheet.getRange('B5').setNumberFormat('#,##0.00');
  reportSheet.getRange('B6').setNumberFormat('#,##0.00');
  reportSheet.getRange('B7').setNumberFormat('0.0');

  reportSheet.getRange(9, 1, 1, 5).setValues(
    [['Категория', 'Потрачено', 'Лимит', 'Процент бюджета', 'Превышение']]
  );
  reportSheet.getRange(9, 1, 1, 5).setFontWeight('bold').setBackground('#e8f0fe');
  reportSheet.setFrozenRows(9);
  reportSheet.setColumnWidths(1, 1, 160);
  reportSheet.setColumnWidths(2, 4, 130);

  SpreadsheetApp.getUi().alert(
    'Листы «Транзакции», «Бюджеты» и «Отчёт» готовы.\n' +
    'Теперь заполните «Настройки проекта» скрипта (API_BASE_URL и т.д.).'
  );
}

/** Возвращает лист по имени или создаёт его. */
function getOrCreateSheet_(spreadsheet, name) {
  return spreadsheet.getSheetByName(name) || spreadsheet.insertSheet(name);
}

/** Возвращает первое число текущего месяца. */
function firstDayOfMonth_() {
  var now = new Date();
  return new Date(now.getFullYear(), now.getMonth(), 1);
}

/** Форматирует значение ячейки в YYYY-MM-DD. */
function formatDate_(value) {
  if (value instanceof Date) {
    return Utilities.formatDate(value, Session.getScriptTimeZone(), 'yyyy-MM-dd');
  }
  var text = String(value || '').trim();
  if (!text) {
    return '';
  }
  // Уже в нужном формате.
  if (/^\d{4}-\d{2}-\d{2}/.test(text)) {
    return text.substring(0, 10);
  }
  var parsed = new Date(text);
  if (isNaN(parsed.getTime())) {
    throw new Error('Некорректная дата: ' + text);
  }
  return Utilities.formatDate(parsed, Session.getScriptTimeZone(), 'yyyy-MM-dd');
}

/** Создаёт пользовательское меню при открытии таблицы. */
function onOpen() {
  SpreadsheetApp.getUi()
    .createMenu('Траты')
    .addItem('Инициализировать листы', 'setupSheets')
    .addSeparator()
    .addItem('Импортировать транзакции', 'addTransactionsFromSheet')
    .addItem('Сохранить бюджеты', 'setBudgetsFromSheet')
    .addItem('Загрузить отчёт', 'loadReport')
    .addItem('Экспортировать транзакции в CSV', 'exportTransactionsCsv')
    .addToUi();
}

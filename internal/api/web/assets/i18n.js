// Interface translations. Keys are the English text; a missing key falls
// back to English. Plural keys hold Intl.PluralRules forms.
"use strict";

(function () {
  const LANGS = { en: "English", ru: "Русский", kk: "Қазақша" };

  const PLURALS = {
    en: {
      n_monitors: { one: "{n} monitor", other: "{n} monitors" },
      n_down: { one: "{n} monitor is down", other: "{n} monitors are down" },
      n_attention: { one: "{n} monitor needs attention", other: "{n} monitors need attention" },
      all_up: { other: "All {n} monitors are up" },
      n_days: { one: "{n} day", other: "{n} days" },
      n_checks: { one: "{n} check", other: "{n} checks" },
    },
    ru: {
      n_monitors: { one: "{n} монитор", few: "{n} монитора", many: "{n} мониторов", other: "{n} монитора" },
      n_down: { one: "{n} монитор недоступен", few: "{n} монитора недоступны", many: "{n} мониторов недоступны", other: "{n} монитора недоступны" },
      n_attention: { one: "{n} монитор требует внимания", few: "{n} монитора требуют внимания", many: "{n} мониторов требуют внимания", other: "{n} монитора требуют внимания" },
      all_up: { other: "Все мониторы доступны ({n})" },
      n_days: { one: "{n} день", few: "{n} дня", many: "{n} дней", other: "{n} дня" },
      n_checks: { one: "{n} проверка", few: "{n} проверки", many: "{n} проверок", other: "{n} проверки" },
    },
    kk: {
      n_monitors: { other: "{n} монитор" },
      n_down: { other: "{n} монитор қолжетімсіз" },
      n_attention: { other: "{n} мониторға назар аудару керек" },
      all_up: { other: "Барлық мониторлар қолжетімді ({n})" },
      n_days: { other: "{n} күн" },
      n_checks: { other: "{n} тексеру" },
    },
  };

  const DICT = {
    ru: {
      // units and time
      "unit.d": "д", "unit.h": "ч", "unit.m": "мин", "unit.s": "с", "ms": "мс",
      "just now": "только что", "{t} ago": "{t} назад", "now": "сейчас", "today": "сегодня",
      "Loading…": "Загрузка…", "Skip to content": "Перейти к содержимому",
      "on": "вкл.", "off": "выкл.", "set": "задан",
      // statuses
      "Up": "Доступен", "Down": "Недоступен", "Degraded": "Ухудшение", "Paused": "На паузе", "Pending": "Ожидание",
      "Cert expiring": "Сертификат истекает", "Slow": "Медленно", "flapping": "нестабилен",
      "Operational": "Работает", "Maintenance": "Обслуживание", "Unknown": "Неизвестно",
      "ok": "ок", "slow": "медленно", "fail": "ошибка",
      // shell and auth
      "Main": "Основное меню", "Monitors": "Мониторы", "Incidents": "Инциденты", "Status page": "Страница статуса", "Settings": "Настройки",
      "Theme: {t}": "Тема: {t}", "theme.system": "системная", "theme.light": "светлая", "theme.dark": "тёмная",
      "Language": "Язык", "Sign out": "Выйти", "Sign out {u}": "Выйти ({u})", "Sign in": "Войти",
      "Username": "Логин", "Password": "Пароль", "Sign in to pingbot": "Вход в pingbot",
      "Uptime monitoring with Telegram alerts.": "Мониторинг доступности с уведомлениями в Telegram.",
      "Create admin account": "Создать администратора", "Setup token": "Токен настройки",
      "Printed once in pingbot's log: docker logs pingbot | grep setup_token": "Выводится один раз в лог pingbot: docker logs pingbot | grep setup_token",
      "At least 10 characters.": "Не меньше 10 символов.", "Repeat password": "Повторите пароль",
      "Passwords do not match.": "Пароли не совпадают.", "Set up pingbot": "Настройка pingbot",
      "Create the first account for the web interface.": "Создайте первую учётную запись для веб-интерфейса.",
      "pingbot is unreachable": "pingbot недоступен", "Can't reach pingbot": "Не удаётся связаться с pingbot",
      "Cancel": "Отмена",
      // dashboard
      "config": "конфиг", "Defined in config.yaml. Edit it there.": "Задан в config.yaml. Изменяется там.",
      "Alerts are not reaching Telegram.": "Уведомления не доходят до Telegram.",
      "Alerts work, but bot commands are not received.": "Уведомления работают, но команды боту не доходят.",
      "Alerts go to Telegram. Last sent {t}.": "Уведомления уходят в Telegram. Последнее — {t}.",
      "Telegram is connected. No alerts sent yet.": "Telegram подключён. Уведомлений ещё не было.",
      "Telegram: waiting for the first contact.": "Telegram: ждём первого ответа.",
      "Unmute": "Включить уведомления", "Muted until {t}": "Тишина до {t}", "Alerts unmuted": "Уведомления включены",
      "No monitors yet": "Мониторов пока нет", "Waiting for the first checks…": "Ждём первых проверок…",
      "All monitors are paused": "Все мониторы на паузе", "The monitor is up": "Монитор доступен",
      "{n} paused": "на паузе: {n}", "{n} waiting for a check": "ждут проверки: {n}",
      "{status} for {dur}": "{status} уже {dur}",
      "Search monitors…": "Поиск мониторов…", "Search monitors": "Поиск мониторов", "Filter by status": "Фильтр по статусу",
      "Mute alerts": "Отключить уведомления", "New monitor": "Новый монитор", "{monitors} on {host}": "{monitors} на {host}",
      "All": "Все", "Add one here, or list targets in config.yaml.": "Добавьте здесь или перечислите цели в config.yaml.",
      "No monitors match.": "Ничего не найдено.", "Monitor": "Монитор", "Last 24 hours": "Последние 24 часа",
      "Uptime": "Доступность", "Response": "Ответ",
      "State changes often; alerts are held until it is stable.": "Состояние часто меняется; уведомления придержаны, пока оно не стабилизируется.",
      "check history": "история проверок", "no data": "нет данных", "{n} failed": "неудачных: {n}", "{n} slow": "медленных: {n}",
      // telegram problems
      "tg.bad_token": "Telegram отклонил токен бота. Проверьте telegram.bot_token.",
      "tg.conflict": "Этот токен бота использует другой процесс, поэтому команды сюда не доходят.",
      "tg.chat_not_found": "Чат не найден. Проверьте telegram.chat_id и что бот добавлен в чат.",
      "tg.forbidden": "Бот не может писать в чат: его заблокировали или удалили. Добавьте его обратно.",
      "tg.rate_limited": "Telegram ограничивает частоту сообщений бота.",
      "tg.server": "У Telegram проблемы на его стороне.",
      "tg.unreachable": "Telegram недоступен с этого сервера.",
      "tg.other": "Telegram вернул ошибку.",
      // mute dialog
      "e.g. 2h30m": "например, 2h30m", "Custom duration": "Своя длительность", "Mute": "Отключить",
      "Alerts muted until {t}": "Уведомления отключены до {t}",
      "Telegram alerts pause for all monitors. Checks keep running; a summary is sent when the mute ends. Up to 7 days.":
        "Уведомления в Telegram приостанавливаются для всех мониторов. Проверки продолжаются; после окончания придёт сводка. До 7 дней.",
      // detail
      "Monitor not found": "Монитор не найден", "Back to monitors": "К мониторам", "Check now": "Проверить сейчас",
      "Failed: {e}": "Ошибка: {e}", "status {c}": "статус {c}", "Slow: {ms}": "Медленно: {ms}", "OK: {ms}": "OK: {ms}",
      "Resume": "Возобновить", "Pause": "Пауза", "Checks resumed": "Проверки возобновлены", "Checks paused": "Проверки приостановлены",
      "Edit": "Изменить", "Delete": "Удалить", "Delete {name}?": "Удалить {name}?",
      "The monitor, its check history and incidents are removed. This cannot be undone.": "Монитор, его история проверок и инциденты будут удалены. Это нельзя отменить.",
      "Monitor deleted": "Монитор удалён",
      "Flapping: the state changes often, so alerts for this monitor are paused until it is stable.":
        "Нестабилен: состояние часто меняется, поэтому уведомления по этому монитору приостановлены, пока оно не стабилизируется.",
      "This monitor comes from config.yaml, so it is edited there (restart pingbot after). Here you can check it now or pause it.":
        "Этот монитор задан в config.yaml, поэтому меняется там (после — перезапустите pingbot). Здесь его можно проверить или поставить на паузу.",
      "Time range": "Период", "Checked every {i}": "Проверка каждые {i}", "last check {t}": "последняя проверка {t}",
      "slow above {ms}": "медленно, если дольше {ms}",
      "Uptime 24h": "Доступность за 24 ч", "Uptime 7 days": "За 7 дней", "Uptime 30 days": "За 30 дней",
      "Avg response 24h": "Средний ответ за 24 ч", "last status {c}": "последний статус {c}", "Response time": "Время ответа",
      "One bar = 30 minutes": "Одна полоска = 30 минут", "Last 24 hours, 30 minute slots": "Последние 24 часа, отрезки по 30 минут",
      "24h ago": "24 ч назад", "Incidents, 30 days": "Инциденты за 30 дней", "Type": "Тип", "Started": "Начало",
      "Duration": "Длительность", "ongoing": "продолжается", "No incidents in the last 30 days.": "За 30 дней инцидентов не было.",
      "Recent checks": "Последние проверки", "Time": "Время", "Result": "Результат", "Code": "Код", "Latency": "Задержка",
      "No checks recorded yet.": "Проверок пока нет.", "No checks in this range yet.": "За этот период проверок нет.",
      "Average response time, {r}": "Среднее время ответа, {r}", "avg {a} · max {m}": "сред. {a} · макс. {m}",
      "all failed": "все неудачны", "{f} of {n} failed": "неудачных: {f} из {n}",
      // form
      "Automatic": "Автоматически", "Follow": "Следовать", "Don't follow": "Не следовать",
      "Header name": "Имя заголовка", "Header value": "Значение заголовка", "Remove header": "Удалить заголовок",
      "Request body": "Тело запроса", "Sent as is. Set Content-Type in headers.": "Отправляется как есть. Content-Type укажите в заголовках.",
      "Expected status: numbers separated by commas.": "Ожидаемый статус: числа через запятую.",
      "Test": "Проверить", "Checking…": "Проверяем…", "Check failed": "Проверка не прошла",
      "Works, but slow": "Работает, но медленно", "Works": "Работает",
      "Save changes": "Сохранить", "Create monitor": "Создать монитор", "Advanced settings": "Дополнительно",
      "Method, headers, check interval, alert thresholds. Empty fields use the defaults.":
        "Метод, заголовки, интервал проверок, пороги уведомлений. Пустые поля берут значения по умолчанию.",
      "Request": "Запрос", "Method": "Метод", "Expected status": "Ожидаемый статус",
      "Comma separated, e.g. 200, 204.": "Через запятую, например 200, 204.",
      "Headers": "Заголовки", "Add header": "Добавить заголовок", "Follow redirects": "Переходить по редиректам",
      "Automatic: follow unless a 3xx is expected.": "Автоматически: переходить, если не ожидается 3xx.",
      "Checks": "Проверки", "Check every": "Проверять каждые", "Like 30s, 2m. At least {min}.": "Например 30s, 2m. Не меньше {min}.",
      "Timeout": "Таймаут", "Up to {max}.": "До {max}.", "Slow above, ms": "Медленно, если дольше (мс)",
      "Marked slow when the response takes longer. Empty = off.": "Ответ дольше считается медленным. Пусто — выключено.",
      "Warn before cert expiry, days": "Предупреждать об истечении сертификата, дней", "https only. 0 = off.": "Только https. 0 — выключено.",
      "Alerts": "Уведомления", "Alert after failed checks": "Уведомлять после неудачных проверок",
      "In a row. Filters out one-off blips.": "Подряд. Отсекает случайные сбои.",
      "Recovered after good checks": "Восстановлен после успешных проверок", "In a row.": "Подряд.",
      "Remind while down": "Напоминать, пока недоступен", "Repeat the alert, e.g. 6h. 0s = off.": "Повтор уведомления, например 6h. 0s — выключено.",
      "Edit {name}": "Изменить {name}",
      "pingbot requests the URL on a schedule and sends a Telegram alert when it stops answering.":
        "pingbot по расписанию запрашивает URL и присылает уведомление в Telegram, когда он перестаёт отвечать.",
      "Name": "Название", "Shown in alerts and on the dashboard.": "Показывается в уведомлениях и на главной.",
      "URL": "URL", "http or https. Test it before saving.": "http или https. Проверьте перед сохранением.",
      "Changes saved": "Изменения сохранены", "Monitor created": "Монитор создан",
      // incidents
      "All monitors": "Все мониторы", "Period": "Период", "No incidents": "Инцидентов нет",
      "Nothing went down in this period.": "За этот период ничего не падало.", "Ended": "Конец", "Reason": "Причина",
      "Every DOWN and degraded period, newest first.": "Все периоды недоступности и ухудшения, сначала новые.",
      // status page settings
      "Show {name}": "Показывать {name}", "Public name for {name}": "Публичное имя для {name}", "Save": "Сохранить",
      "A public page with up/down state and uptime. URLs and error details are never shown.":
        "Публичная страница с состоянием и доступностью. URL и тексты ошибок не показываются.",
      "Open page": "Открыть страницу", "Publish the status page at": "Опубликовать страницу статуса по адресу",
      "Title": "Заголовок", "Description": "Описание", "Optional text under the title.": "Необязательный текст под заголовком.",
      "Shown monitors": "Показываемые мониторы", "Public name is what visitors see.": "Публичное имя видят посетители.",
      "Show": "Показывать", "Public name": "Публичное имя", "No monitors yet.": "Мониторов пока нет.",
      "Status page saved": "Страница статуса сохранена",
      // settings
      "Created": "Создан", "Actions": "Действия", "you": "вы",
      "They are signed out and can no longer sign in.": "Пользователь будет разлогинен и больше не сможет войти.",
      "User deleted": "Пользователь удалён", "Change password": "Сменить пароль", "Current password": "Текущий пароль",
      "New password": "Новый пароль", "At least 10 characters. Other sessions are signed out.": "Не меньше 10 символов. Другие сеансы будут завершены.",
      "Password changed": "Пароль изменён", "Add user": "Добавить пользователя", "User added": "Пользователь добавлен",
      "Signed in as {u}.": "Вы вошли как {u}.", "Your password": "Ваш пароль", "System": "Система", "Version": "Версия",
      "Host": "Хост", "Storage": "Хранилище", "{s}, history kept {r}": "{s}, история хранится {r}",
      "Own network check": "Проверка своей сети", "Heartbeat": "Heartbeat", "not set (open)": "не задан (открыт)",
      "Trust proxy headers": "Доверять заголовкам прокси", "Default interval / timeout": "Интервал / таймаут по умолчанию",
      "DOWN / UP after": "Недоступен / восстановлен после", "{a} / {b} checks": "{a} / {b} проверок подряд",
      "Cert warning": "Предупреждение о сертификате", "Reminders while down": "Напоминания при недоступности",
      "Flap detection": "Обнаружение нестабильности", "{n} changes in {w}": "{n} смен за {w}",
      "These come from config.yaml.": "Эти значения берутся из config.yaml.", "Users": "Пользователи",
      "Every user has full access.": "У всех пользователей полный доступ.",
      // public status page
      "Service status": "Статус сервисов", "All systems operational": "Все системы работают",
      "Some systems are degraded": "Часть систем работает с перебоями", "Partial outage": "Частичный сбой",
      "Major outage": "Крупный сбой", "Status unknown": "Статус неизвестен", "{p} uptime": "доступность {p}",
      "{label}: last 30 days": "{label}: последние 30 дней", "30 days ago": "30 дней назад",
      "Nothing is published yet.": "Пока ничего не опубликовано.",
      "Updated {t} · refreshes every minute": "Обновлено {t} · обновляется каждую минуту",
      "No status page here": "Здесь нет страницы статуса", "The status page is not enabled.": "Страница статуса не включена.",
      "Status is unavailable right now.": "Статус сейчас недоступен.",
    },
    kk: {
      "unit.d": "күн", "unit.h": "сағ", "unit.m": "мин", "unit.s": "с", "ms": "мс",
      "just now": "жаңа ғана", "{t} ago": "{t} бұрын", "now": "қазір", "today": "бүгін",
      "Loading…": "Жүктелуде…", "Skip to content": "Мазмұнға өту",
      "on": "қосулы", "off": "өшірулі", "set": "орнатылған",
      "Up": "Қолжетімді", "Down": "Қолжетімсіз", "Degraded": "Нашарлады", "Paused": "Кідіртілді", "Pending": "Күтуде",
      "Cert expiring": "Сертификат мерзімі бітуде", "Slow": "Баяу", "flapping": "тұрақсыз",
      "Operational": "Жұмыс істейді", "Maintenance": "Техникалық қызмет", "Unknown": "Белгісіз",
      "ok": "ок", "slow": "баяу", "fail": "сәтсіз",
      "Main": "Негізгі мәзір", "Monitors": "Мониторлар", "Incidents": "Инциденттер", "Status page": "Күй беті", "Settings": "Баптаулар",
      "Theme: {t}": "Тақырып: {t}", "theme.system": "жүйелік", "theme.light": "ашық", "theme.dark": "қараңғы",
      "Language": "Тіл", "Sign out": "Шығу", "Sign out {u}": "Шығу ({u})", "Sign in": "Кіру",
      "Username": "Пайдаланушы аты", "Password": "Құпиясөз", "Sign in to pingbot": "pingbot-қа кіру",
      "Uptime monitoring with Telegram alerts.": "Telegram хабарламалары бар қолжетімділік мониторингі.",
      "Create admin account": "Әкімші тіркелгісін жасау", "Setup token": "Баптау токені",
      "Printed once in pingbot's log: docker logs pingbot | grep setup_token": "pingbot журналына бір рет шығады: docker logs pingbot | grep setup_token",
      "At least 10 characters.": "Кемінде 10 таңба.", "Repeat password": "Құпиясөзді қайталаңыз",
      "Passwords do not match.": "Құпиясөздер сәйкес емес.", "Set up pingbot": "pingbot баптауы",
      "Create the first account for the web interface.": "Веб-интерфейс үшін алғашқы тіркелгіні жасаңыз.",
      "pingbot is unreachable": "pingbot қолжетімсіз", "Can't reach pingbot": "pingbot-қа қосылу мүмкін емес",
      "Cancel": "Бас тарту",
      "config": "конфиг", "Defined in config.yaml. Edit it there.": "config.yaml ішінде анықталған. Сонда өзгертіледі.",
      "Alerts are not reaching Telegram.": "Хабарламалар Telegram-ға жетпейді.",
      "Alerts work, but bot commands are not received.": "Хабарламалар жұмыс істейді, бірақ бот командаларды қабылдамайды.",
      "Alerts go to Telegram. Last sent {t}.": "Хабарламалар Telegram-ға жіберіледі. Соңғысы — {t}.",
      "Telegram is connected. No alerts sent yet.": "Telegram қосылған. Әзірге хабарлама жіберілген жоқ.",
      "Telegram: waiting for the first contact.": "Telegram: алғашқы жауап күтілуде.",
      "Unmute": "Хабарламаларды қосу", "Muted until {t}": "{t} дейін үнсіз", "Alerts unmuted": "Хабарламалар қосылды",
      "No monitors yet": "Әзірге монитор жоқ", "Waiting for the first checks…": "Алғашқы тексерулер күтілуде…",
      "All monitors are paused": "Барлық мониторлар кідіртілген", "The monitor is up": "Монитор қолжетімді",
      "{n} paused": "кідіртілген: {n}", "{n} waiting for a check": "тексеруді күтуде: {n}",
      "{status} for {dur}": "{status}: {dur} бойы",
      "Search monitors…": "Мониторларды іздеу…", "Search monitors": "Мониторларды іздеу", "Filter by status": "Күй бойынша сүзу",
      "Mute alerts": "Хабарламаларды өшіру", "New monitor": "Жаңа монитор", "{monitors} on {host}": "{host} хостында {monitors}",
      "All": "Барлығы", "Add one here, or list targets in config.yaml.": "Осы жерде қосыңыз немесе config.yaml ішінде көрсетіңіз.",
      "No monitors match.": "Ештеңе табылмады.", "Monitor": "Монитор", "Last 24 hours": "Соңғы 24 сағат",
      "Uptime": "Қолжетімділік", "Response": "Жауап",
      "State changes often; alerts are held until it is stable.": "Күйі жиі өзгереді; тұрақталғанша хабарламалар тоқтатылады.",
      "check history": "тексеру тарихы", "no data": "дерек жоқ", "{n} failed": "сәтсіз: {n}", "{n} slow": "баяу: {n}",
      "tg.bad_token": "Telegram бот токенін қабылдамады. telegram.bot_token мәнін тексеріңіз.",
      "tg.conflict": "Бұл бот токенін басқа процесс пайдаланып жатыр, сондықтан командалар мұнда жетпейді.",
      "tg.chat_not_found": "Чат табылмады. telegram.chat_id мәнін және боттың чатқа қосылғанын тексеріңіз.",
      "tg.forbidden": "Бот чатқа жаза алмайды: ол бұғатталған немесе шығарылған. Оны қайта қосыңыз.",
      "tg.rate_limited": "Telegram боттың хабарлама жиілігін шектеп отыр.",
      "tg.server": "Telegram жағында ақау бар.",
      "tg.unreachable": "Бұл серверден Telegram қолжетімсіз.",
      "tg.other": "Telegram қате қайтарды.",
      "e.g. 2h30m": "мысалы, 2h30m", "Custom duration": "Өз ұзақтығы", "Mute": "Өшіру",
      "Alerts muted until {t}": "Хабарламалар {t} дейін өшірілді",
      "Telegram alerts pause for all monitors. Checks keep running; a summary is sent when the mute ends. Up to 7 days.":
        "Telegram хабарламалары барлық мониторлар үшін тоқтатылады. Тексерулер жалғасады; үнсіз режим біткенде қорытынды жіберіледі. 7 күнге дейін.",
      "Monitor not found": "Монитор табылмады", "Back to monitors": "Мониторларға оралу", "Check now": "Қазір тексеру",
      "Failed: {e}": "Сәтсіз: {e}", "status {c}": "статус {c}", "Slow: {ms}": "Баяу: {ms}", "OK: {ms}": "OK: {ms}",
      "Resume": "Жалғастыру", "Pause": "Кідірту", "Checks resumed": "Тексерулер жалғасты", "Checks paused": "Тексерулер кідіртілді",
      "Edit": "Өзгерту", "Delete": "Жою", "Delete {name}?": "{name} жойылсын ба?",
      "The monitor, its check history and incidents are removed. This cannot be undone.": "Монитор, оның тексеру тарихы мен инциденттері жойылады. Мұны қайтару мүмкін емес.",
      "Monitor deleted": "Монитор жойылды",
      "Flapping: the state changes often, so alerts for this monitor are paused until it is stable.":
        "Тұрақсыз: күйі жиі өзгереді, сондықтан тұрақталғанша бұл монитор бойынша хабарламалар тоқтатылды.",
      "This monitor comes from config.yaml, so it is edited there (restart pingbot after). Here you can check it now or pause it.":
        "Бұл монитор config.yaml ішінде анықталған, сондықтан сонда өзгертіледі (кейін pingbot-ты қайта іске қосыңыз). Мұнда оны тексеруге немесе кідіртуге болады.",
      "Time range": "Кезең", "Checked every {i}": "Әр {i} сайын тексеріледі", "last check {t}": "соңғы тексеру {t}",
      "slow above {ms}": "{ms} асса — баяу",
      "Uptime 24h": "24 сағаттағы қолжетімділік", "Uptime 7 days": "7 күнде", "Uptime 30 days": "30 күнде",
      "Avg response 24h": "24 сағаттағы орташа жауап", "last status {c}": "соңғы статус {c}", "Response time": "Жауап уақыты",
      "One bar = 30 minutes": "Бір жолақ = 30 минут", "Last 24 hours, 30 minute slots": "Соңғы 24 сағат, 30 минуттық аралықтар",
      "24h ago": "24 сағат бұрын", "Incidents, 30 days": "30 күндегі инциденттер", "Type": "Түрі", "Started": "Басталды",
      "Duration": "Ұзақтығы", "ongoing": "жалғасуда", "No incidents in the last 30 days.": "Соңғы 30 күнде инцидент болған жоқ.",
      "Recent checks": "Соңғы тексерулер", "Time": "Уақыт", "Result": "Нәтиже", "Code": "Код", "Latency": "Кідіріс",
      "No checks recorded yet.": "Әзірге тексеру жоқ.", "No checks in this range yet.": "Бұл кезеңде тексеру жоқ.",
      "Average response time, {r}": "Орташа жауап уақыты, {r}", "avg {a} · max {m}": "орт. {a} · макс. {m}",
      "all failed": "барлығы сәтсіз", "{f} of {n} failed": "{n} ішінен {f} сәтсіз",
      "Automatic": "Автоматты", "Follow": "Өту", "Don't follow": "Өтпеу",
      "Header name": "Тақырып атауы", "Header value": "Тақырып мәні", "Remove header": "Тақырыпты жою",
      "Request body": "Сұрау денесі", "Sent as is. Set Content-Type in headers.": "Сол күйінде жіберіледі. Content-Type тақырыптарда көрсетіледі.",
      "Expected status: numbers separated by commas.": "Күтілетін статус: үтір арқылы сандар.",
      "Test": "Тексеру", "Checking…": "Тексерілуде…", "Check failed": "Тексеру сәтсіз",
      "Works, but slow": "Жұмыс істейді, бірақ баяу", "Works": "Жұмыс істейді",
      "Save changes": "Сақтау", "Create monitor": "Монитор жасау", "Advanced settings": "Қосымша баптаулар",
      "Method, headers, check interval, alert thresholds. Empty fields use the defaults.":
        "Әдіс, тақырыптар, тексеру аралығы, хабарлама шектері. Бос өрістер әдепкі мәндерді алады.",
      "Request": "Сұрау", "Method": "Әдіс", "Expected status": "Күтілетін статус",
      "Comma separated, e.g. 200, 204.": "Үтір арқылы, мысалы 200, 204.",
      "Headers": "Тақырыптар", "Add header": "Тақырып қосу", "Follow redirects": "Қайта бағыттауларға өту",
      "Automatic: follow unless a 3xx is expected.": "Автоматты: 3xx күтілмесе, өту.",
      "Checks": "Тексерулер", "Check every": "Тексеру аралығы", "Like 30s, 2m. At least {min}.": "Мысалы 30s, 2m. Кемінде {min}.",
      "Timeout": "Күту уақыты", "Up to {max}.": "{max} дейін.", "Slow above, ms": "Баяу шегі, мс",
      "Marked slow when the response takes longer. Empty = off.": "Жауап ұзағырақ болса, баяу деп белгіленеді. Бос — өшірулі.",
      "Warn before cert expiry, days": "Сертификат мерзімі біткенге дейін ескерту, күн", "https only. 0 = off.": "Тек https. 0 — өшірулі.",
      "Alerts": "Хабарламалар", "Alert after failed checks": "Сәтсіз тексерулерден кейін хабарлау",
      "In a row. Filters out one-off blips.": "Қатарынан. Кездейсоқ ақауларды елемейді.",
      "Recovered after good checks": "Сәтті тексерулерден кейін қалпына келді", "In a row.": "Қатарынан.",
      "Remind while down": "Қолжетімсіз кезде еске салу", "Repeat the alert, e.g. 6h. 0s = off.": "Хабарламаны қайталау, мысалы 6h. 0s — өшірулі.",
      "Edit {name}": "{name} өзгерту",
      "pingbot requests the URL on a schedule and sends a Telegram alert when it stops answering.":
        "pingbot URL-ді кесте бойынша сұрайды және ол жауап бермей қалғанда Telegram-ға хабарлама жібереді.",
      "Name": "Атауы", "Shown in alerts and on the dashboard.": "Хабарламаларда және басты бетте көрсетіледі.",
      "URL": "URL", "http or https. Test it before saving.": "http немесе https. Сақтамас бұрын тексеріңіз.",
      "Changes saved": "Өзгерістер сақталды", "Monitor created": "Монитор жасалды",
      "All monitors": "Барлық мониторлар", "Period": "Кезең", "No incidents": "Инцидент жоқ",
      "Nothing went down in this period.": "Бұл кезеңде ештеңе істен шыққан жоқ.", "Ended": "Аяқталды", "Reason": "Себебі",
      "Every DOWN and degraded period, newest first.": "Қолжетімсіздік пен нашарлаудың барлық кезеңдері, жаңалары басында.",
      "Show {name}": "{name} көрсету", "Public name for {name}": "{name} үшін жария атау", "Save": "Сақтау",
      "A public page with up/down state and uptime. URLs and error details are never shown.":
        "Күйі мен қолжетімділігі көрсетілетін жария бет. URL мен қате мәтіндері көрсетілмейді.",
      "Open page": "Бетті ашу", "Publish the status page at": "Күй бетін мына мекенжайда жариялау:",
      "Title": "Тақырыбы", "Description": "Сипаттама", "Optional text under the title.": "Тақырып астындағы қосымша мәтін.",
      "Shown monitors": "Көрсетілетін мониторлар", "Public name is what visitors see.": "Келушілер жария атауды көреді.",
      "Show": "Көрсету", "Public name": "Жария атау", "No monitors yet.": "Әзірге монитор жоқ.",
      "Status page saved": "Күй беті сақталды",
      "Created": "Жасалған", "Actions": "Әрекеттер", "you": "сіз",
      "They are signed out and can no longer sign in.": "Пайдаланушы жүйеден шығарылады және енді кіре алмайды.",
      "User deleted": "Пайдаланушы жойылды", "Change password": "Құпиясөзді өзгерту", "Current password": "Ағымдағы құпиясөз",
      "New password": "Жаңа құпиясөз", "At least 10 characters. Other sessions are signed out.": "Кемінде 10 таңба. Басқа сеанстар аяқталады.",
      "Password changed": "Құпиясөз өзгертілді", "Add user": "Пайдаланушы қосу", "User added": "Пайдаланушы қосылды",
      "Signed in as {u}.": "Сіз {u} ретінде кірдіңіз.", "Your password": "Сіздің құпиясөзіңіз", "System": "Жүйе", "Version": "Нұсқа",
      "Host": "Хост", "Storage": "Сақтау орны", "{s}, history kept {r}": "{s}, тарих {r} сақталады",
      "Own network check": "Өз желісін тексеру", "Heartbeat": "Heartbeat", "not set (open)": "орнатылмаған (ашық)",
      "Trust proxy headers": "Прокси тақырыптарына сену", "Default interval / timeout": "Әдепкі аралық / күту уақыты",
      "DOWN / UP after": "Қолжетімсіз / қалпына келді", "{a} / {b} checks": "қатарынан {a} / {b} тексеру",
      "Cert warning": "Сертификат туралы ескерту", "Reminders while down": "Қолжетімсіз кезде еске салу",
      "Flap detection": "Тұрақсыздықты анықтау", "{n} changes in {w}": "{w} ішінде {n} өзгеріс",
      "These come from config.yaml.": "Бұл мәндер config.yaml файлынан алынады.", "Users": "Пайдаланушылар",
      "Every user has full access.": "Барлық пайдаланушының толық қолжетімділігі бар.",
      "Service status": "Қызметтер күйі", "All systems operational": "Барлық жүйелер жұмыс істейді",
      "Some systems are degraded": "Кейбір жүйелерде ақаулар бар", "Partial outage": "Ішінара істен шығу",
      "Major outage": "Ауқымды істен шығу", "Status unknown": "Күйі белгісіз", "{p} uptime": "қолжетімділік {p}",
      "{label}: last 30 days": "{label}: соңғы 30 күн", "30 days ago": "30 күн бұрын",
      "Nothing is published yet.": "Әзірге ештеңе жарияланбаған.",
      "Updated {t} · refreshes every minute": "Жаңартылды: {t} · әр минут сайын жаңарады",
      "No status page here": "Мұнда күй беті жоқ", "The status page is not enabled.": "Күй беті қосылмаған.",
      "Status is unavailable right now.": "Күй қазір қолжетімсіз.",
    },
  };

  // English texts for symbolic keys.
  const EN = {
    "unit.d": "d", "unit.h": "h", "unit.m": "m", "unit.s": "s", "ms": "ms",
    "theme.system": "system", "theme.light": "light", "theme.dark": "dark",
    "tg.bad_token": "Telegram rejected the bot token. Check telegram.bot_token.",
    "tg.conflict": "Another process is using this bot token, so bot commands are not received here.",
    "tg.chat_not_found": "Chat not found. Check telegram.chat_id and that the bot was added to the chat.",
    "tg.forbidden": "The bot cannot write to the chat: it was blocked or removed. Add it back.",
    "tg.rate_limited": "Telegram is rate limiting the bot.",
    "tg.server": "Telegram is having problems on its side.",
    "tg.unreachable": "Telegram is unreachable from this server.",
    "tg.other": "Telegram returned an error.",
  };

  function pick() {
    try {
      const saved = localStorage.getItem("pingbot-lang");
      if (saved && LANGS[saved]) return saved;
    } catch (e) { /* storage blocked */ }
    for (const l of navigator.languages || [navigator.language || "en"]) {
      const base = String(l).toLowerCase().split("-")[0];
      if (LANGS[base]) return base;
    }
    return "en";
  }

  const lang = pick();
  document.documentElement.lang = lang;
  const plural = new Intl.PluralRules(lang);

  function fill(s, p) {
    return p ? s.replace(/\{(\w+)\}/g, (m, k) => (p[k] === undefined ? m : String(p[k]))) : s;
  }
  function t(key, p) {
    const d = DICT[lang];
    return fill((d && d[key]) || EN[key] || key, p);
  }
  function tn(key, n, p) {
    const forms = PLURALS[lang][key] || PLURALS.en[key];
    const s = forms[plural.select(n)] || forms.other;
    return fill(s, Object.assign({ n }, p));
  }
  function setLang(l) {
    try { localStorage.setItem("pingbot-lang", l); } catch (e) { /* ignore */ }
    location.reload(); // formatters and texts are built once per load
  }

  window.pingbotI18n = { lang, langs: LANGS, t, tn, setLang };
})();

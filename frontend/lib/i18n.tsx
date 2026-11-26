"use client";

import { createContext, useContext, useEffect, useMemo, useState } from "react";

export type Lang = "ru" | "kk" | "en";

export interface Dictionary {
  nav: { how: string; scenarios: string; features: string; channels: string; ctaButton: string };
  hero: {
    badgePill: string;
    badgeText: string;
    chat: { contactName: string; userMsg: string; typingLabel: string; ziz1: string; statusLabel: string; ziz2: string };
    heading: string[];
    sub: string;
    ctaPrimary: string;
    ctaSecondary: string;
  };
  ticker: string[];
  how: {
    tag: string;
    heading: string[];
    sub: string;
    steps: { title: string; text: string }[];
  };
  scenarios: {
    tag: string;
    heading: string[];
    sub: string;
    items: { title: string; msg: string; did: string }[];
  };
  features: {
    tag: string;
    heading: string[];
    rows: { tag: string; heading: string[]; text: string; list: string[] }[];
    mock: {
      call: { label: string; live: string; restName: string; restNum: string; transcriptTag: string; zizLine: string; themLine: string };
      forward: { fwdTag: string; fwdText: string; noteLabel: string; note: string; yes: string; no: string };
      photo: { tag: string; result: string; detail: string; action1: string; action2: string };
      history: {
        header: string;
        item1Name: string;
        item1Time: string;
        item2Name: string;
        item2Time: string;
        item3Name: string;
        item3Time: string;
        doneBadge: string;
        soonBadge: string;
        tile1Label: string;
        tile2Label: string;
      };
    };
  };
  channels: {
    tag: string;
    heading: string[];
    sub: string;
    items: { label: string; note: string }[];
  };
  cta: {
    tag: string;
    heading: string;
    sub: string;
    button: string;
    note: string;
    privacyPrefix: string;
    privacyLinkText: string;
  };
  footer: {
    tagline: string;
    productHeading: string;
    contactHeading: string;
    links: { how: string; scenarios: string; features: string; channels: string };
    privacy: string;
    rights: string;
    madeIn: string;
  };
  privacyPage: { back: string; draftBadge: string; title: string; intro: string; languageNote: string };
}

const ru: Dictionary = {
  nav: { how: "Как работает", scenarios: "Сценарии", features: "Возможности", channels: "Каналы", ctaButton: "Написать Ziz" },
  hero: {
    badgePill: "Тест",
    badgeText: "сейчас закрытый период · Казахстан",
    chat: {
      contactName: "Ziz",
      userMsg: "Забронируй столик в «Полосатом коте» на четверых, сегодня в 19:00",
      typingLabel: "печатает…",
      ziz1: "Нашёл «Полосатый кот», Кунаева 10. Пишу администратору в WhatsApp — подтвержу, как ответят.",
      statusLabel: "Переписка с заведением · обычно до 15 минут",
      ziz2: "Готово! Стол на 4, сегодня в 19:00. Отменить можно одним словом.",
    },
    heading: ["Напиши, что нужно.", "Ziz сделает."],
    sub: "Бронирует, звонит, ищет и помнит за вас — прямо в Telegram, WhatsApp или iMessage. Ничего не отправляет и не платит без вашего явного «да».",
    ctaPrimary: "Написать в Telegram",
    ctaSecondary: "Как это работает",
  },
  ticker: [
    "Кино и афиша",
    "Рестораны и брони",
    "Напоминания и брифинг",
    "Gmail и Календарь",
    "Classroom и Платонус",
    "Документы и презентации",
    "Авиабилеты",
    "Фото и стикеры",
    "Группы",
  ],
  how: {
    tag: "Как работает",
    heading: ["Три шага", "до готового дела"],
    sub: "Никаких долгих форм и настроек. Просто напишите, что нужно, — как обычное сообщение другу.",
    steps: [
      { title: "Скажите, как есть", text: "«Найди маме хорошего врача на завтра» — этого уже достаточно, никакой формы и настроек." },
      { title: "Ziz берёт рутину", text: "Ищет, пишет и звонит, пока вы заняты своими делами — и не теряет задачу через два дня." },
      { title: "Вы говорите «да»", text: "Письма, брони, звонки и оплата — только после вашего явного подтверждения. Никаких сюрпризов." },
    ],
  },
  scenarios: {
    tag: "Сценарии",
    heading: ["Сообщение —", "и дело сделано"],
    sub: "Шесть примеров того, что Ziz делает прямо сейчас — без абстракций, по-настоящему.",
    items: [
      {
        title: "Кино и афиша",
        msg: "«Возьми билеты на новый фильм в субботу вечером, на двоих»",
        did: "Нашёл сеанс и места в зале, прислал ссылку на оплату — платите сами, в один клик.",
      },
      {
        title: "Рестораны и брони",
        msg: "«Забронируй столик в «Полосатом коте» на четверых, сегодня в 19:00»",
        did: "Написал администратору в WhatsApp (или позвонил), подтвердил бронь и написал, когда будет готово.",
      },
      {
        title: "Напоминания и брифинг",
        msg: "«Напомни про зубного в пятницу в 10:30. И присылай брифинг по утрам»",
        did: "Поставил напоминание и включил утренний брифинг: погода, курс, дела на день — одним сообщением.",
      },
      {
        title: "Gmail, Календарь, учёба",
        msg: "«Что нового от преподавателя и какие дедлайны на этой неделе?»",
        did: "Проверил почту, календарь, Classroom и Платонус — собрал короткую сводку дедлайнов и событий.",
      },
      {
        title: "Документы и презентации",
        msg: "«Сделай презентацию про рынок кофеен в Астане. И акт по образцу с рабочего стола»",
        did: "Собрал презентацию с фактами и ссылками, а акт — по вашему шаблону. Файл и ссылка — в чат.",
      },
      {
        title: "Авиабилеты",
        msg: "«Найди билеты Астана — Алматы дешевле 20 000 на выходные»",
        did: "Нашёл и сравнил варианты, поставил билет на слежение — напишет, если станет дешевле.",
      },
    ],
  },
  features: {
    tag: "Возможности",
    heading: ["Делает руками то,", "что вы делали бы сами"],
    rows: [
      {
        tag: "Голос",
        heading: ["Звучит как человек.", "Не как робот."],
        text: "Ziz ведёт живой разговор по телефону — слышит ответ, уточняет детали, ждёт в очереди вместо вас и проходит голосовое меню колл-центра.",
        list: ["Естественные паузы и интонации", "Отвечает на уточняющие вопросы", "Казахский и русский языки", "Переспрашивает, если не понял ответ"],
      },
      {
        tag: "Умный форвард",
        heading: ["Просто перешлите.", "Ziz поймёт, что делать."],
        text: "Перешлите приглашение, счёт или переписку — Ziz поймёт контекст и сам предложит подходящее действие. Ничего не делает сам — сначала спросит «да».",
        list: [
          "Приглашение на мероприятие → подберёт билеты",
          "Дата или просьба → поставит напоминание",
          "Предложение встретиться → поможет договориться о времени",
          "Если неясно — перескажет и спросит, чем помочь",
        ],
      },
      {
        tag: "Фото",
        heading: ["Сфотографируйте.", "Ziz разберётся."],
        text: "Товар, чек, тарелка или банковская выписка — просто пришлите фото или PDF. Ziz поймёт, что на нём, и предложит действие.",
        list: [
          "Товар на фото → подскажет модель и где купить",
          "Еда → посчитает примерные калории",
          "Убрать фон, подпись, качество → отредактирует фото",
          "Фото → стикерпак в Telegram",
          "PDF-выписка банка → разберёт расходы по категориям",
        ],
      },
      {
        tag: "Память и группы",
        heading: ["Помнит всё,", "вместо вас."],
        text: "История дел, напоминания о визитах и отмена одним сообщением. В семейном или рабочем чате — спросите «Ziz, что я пропустил?» и получите сводку.",
        list: [
          "Напомнит заранее о визите",
          "Отменит бронь по вашей просьбе",
          "Сводка пропущенного в групповом чате",
          "Покажет историю того, что сделал",
        ],
      },
    ],
    mock: {
      call: {
        label: "Активный звонок",
        live: "Live",
        restName: "Полосатый кот",
        restNum: "+7 701 *** **12",
        transcriptTag: "Транскрипт",
        zizLine: "Здравствуйте, хочу забронировать столик на четверых…",
        themLine: "Конечно! У окна или в зале?",
      },
      forward: {
        fwdTag: "Переслано",
        fwdText: "«Го на день рождения к Асель в субботу, в 18:00, ресторан „Жёлтый фонарь“»",
        noteLabel: "Ziz",
        note: "Поставить напоминание на субботу, 17:30, чтобы успеть собраться?",
        yes: "Да, поставь",
        no: "Не сейчас",
      },
      photo: { tag: "Фото получено", result: "Vantex Runner 90", detail: "Бежевый · замша и сетка", action1: "Где купить", action2: "Похожие модели" },
      history: {
        header: "История дел",
        item1Name: "Полосатый кот · 4 персоны",
        item1Time: "Сегодня, 19:00",
        item2Name: "Орион · 2 билета",
        item2Time: "Завтра, 20:30",
        item3Name: "Семейный чат",
        item3Time: "Сводка за день",
        doneBadge: "Готово",
        soonBadge: "Скоро",
        tile1Label: "дел",
        tile2Label: "отмен",
      },
    },
  },
  channels: {
    tag: "Каналы",
    heading: ["Живёт там,", "где вы пишете"],
    sub: "Один Ziz — везде один и тот же: помнит контекст и продолжает дело в любом канале.",
    items: [
      { label: "Telegram", note: "Основной канал: карточки, кнопки, фото и голос" },
      { label: "WhatsApp", note: "Пишите как другу — брони и фото работают так же" },
      { label: "iMessage", note: "Через Mac-ретранслятор, без лишних приложений" },
      { label: "Приложение", note: "Чат, история дел и файлы в своём интерфейсе (тест)" },
      { label: "Mac", note: "Ziz подключается к компьютеру и помогает с рутиной" },
      { label: "Windows", note: "То же самое для компьютера на Windows" },
    ],
  },
  cta: {
    tag: "Начать",
    heading: "Готовы начать?",
    sub: "Напишите «привет» — Ziz подскажет, с чего начать.",
    button: "Написать Ziz в Telegram",
    note: "Сейчас закрытый бесплатный тест · Казахстан. Если доступ ограничен, Ziz сам предложит лист ожидания и напишет, когда придёт ваша очередь.",
    privacyPrefix: "Деньги и данные карт никогда не проходят через Ziz.",
    privacyLinkText: "Политика конфиденциальности",
  },
  footer: {
    tagline: "Личный ИИ-друг, который пишет, звонит и помнит за вас. Один запрос — и дело сделано.",
    productHeading: "Продукт",
    contactHeading: "Связь",
    links: { how: "Как работает", scenarios: "Сценарии", features: "Возможности", channels: "Каналы" },
    privacy: "Приватность",
    rights: "Все права защищены.",
    madeIn: "Сделано в Казахстане",
  },
  privacyPage: {
    back: "← На главную",
    draftBadge: "Черновик",
    title: "Политика конфиденциальности",
    intro: "Полный текст — так, как его видит пользователь в чате с Ziz.",
    languageNote: "Текст политики пока доступен только на русском языке.",
  },
};

const kk: Dictionary = {
  nav: { how: "Қалай жұмыс істейді", scenarios: "Сценарийлер", features: "Мүмкіндіктер", channels: "Арналар", ctaButton: "Ziz-ге жазу" },
  hero: {
    badgePill: "Тест",
    badgeText: "қазір жабық кезең · Қазақстан",
    chat: {
      contactName: "Ziz",
      userMsg: "«Жолақты мысық» мейрамханасында бүгін сағат 19:00-ге төртеуге үстел брондай",
      typingLabel: "жазып жатыр…",
      ziz1: "«Жолақты мысық» мейрамханасын таптым, Құнаев 10. Әкімшіге WhatsApp-қа жазамын — жауап берген бойда растайтын боламын.",
      statusLabel: "Мекемемен хат-хабар · әдетте 15 минутқа дейін",
      ziz2: "Дайын! Бүгін 19:00-ге 4 адамға үстел. Бір сөзбен болдырмауға болады.",
    },
    heading: ["Керегіңді жаз.", "Ziz істейді."],
    sub: "Брондайды, қоңырау шалады, іздейді және есіңізде сақтап отырады — Telegram, WhatsApp немесе iMessage-те. Сіздің нақты «иә» дегеніңізсіз ешнәрсе жібермейді және төлемейді.",
    ctaPrimary: "Telegram-ға жазу",
    ctaSecondary: "Қалай жұмыс істейді",
  },
  ticker: [
    "Кино және афиша",
    "Мейрамхана және брон",
    "Еске салу және брифинг",
    "Gmail және Күнтізбе",
    "Classroom және Platonus",
    "Құжат және презентация",
    "Әуе билеттері",
    "Фото және стикер",
    "Топтар",
  ],
  how: {
    tag: "Қалай жұмыс істейді",
    heading: ["Дайын іске дейінгі", "үш қадам"],
    sub: "Ұзақ форма мен баптау жоқ. Керегіңізді жай ғана жазыңыз — досыңызға хабарлама жазғандай.",
    steps: [
      { title: "Бар болғанын айтыңыз", text: "«Анама ертеңге жақсы дәрігер тап» — осы да жеткілікті, форма да, баптау да керек емес." },
      { title: "Ziz күнделікті істі алады", text: "Іздейді, жазады және қоңырау шалады, сіз өз ісіңізбен айналысып жатқанда — және тапсырманы екі күннен кейін жоғалтпайды." },
      { title: "Сіз «иә» дейсіз", text: "Хат, брон, қоңырау және төлем — тек сіздің нақты растауыңыздан кейін ғана. Ешбір тосынсый жоқ." },
    ],
  },
  scenarios: {
    tag: "Сценарийлер",
    heading: ["Хабарлама —", "және іс бітті"],
    sub: "Ziz қазір нақты істеп жатқан алты мысал — абстракциясыз, шынымен.",
    items: [
      {
        title: "Кино және афиша",
        msg: "«Сенбі кеште жаңа фильмге екі билет ал»",
        did: "Сеанс пен орындарды тапты, төлем сілтемесін жіберді — өзіңіз бір түртіммен төлейсіз.",
      },
      {
        title: "Мейрамхана және брон",
        msg: "«Жолақты мысық мейрамханасында бүгін 19:00-ге төртеуге үстел брондай»",
        did: "Әкімшіге WhatsApp-қа жазды (немесе қоңырау шалды), бронды растады және дайын болған кезде хабарлады.",
      },
      {
        title: "Еске салу және брифинг",
        msg: "«Жұма күні 10:30-ға тіс дәрігеріне еске салғыш қой. Және таңертең брифинг жібер»",
        did: "Еске салғыш қойды және таңғы брифингті қосты: ауа райы, бағам, бүгінгі істер — бір хабарламада.",
      },
      {
        title: "Gmail, Күнтізбе, оқу",
        msg: "«Оқытушыдан не жаңалық бар және осы апта қандай дедлайндар бар?»",
        did: "Поштаны, күнтізбені, Classroom және Platonus-ты тексерді — дедлайн мен оқиғалардың қысқа жинағын жасады.",
      },
      {
        title: "Құжат және презентация",
        msg: "«Астанадағы кофехана рыногы туралы презентация жаса. Және компьютердегі үлгі бойынша акт жаса»",
        did: "Фактілер мен сілтемелері бар презентация жинады, актіні — үлгіңіз бойынша. Файл мен сілтеме — чатта.",
      },
      {
        title: "Әуе билеттері",
        msg: "«Астана — Алматы билеттерін 20 000-нан арзанын тап, демалыс күндеріне»",
        did: "Нұсқаларды тапты және салыстырды, бағаны бақылауға қойды — арзандаса, хабарлайды.",
      },
    ],
  },
  features: {
    tag: "Мүмкіндіктер",
    heading: ["Өзіңіз істейтінді", "қолмен істейді"],
    rows: [
      {
        tag: "Дауыс",
        heading: ["Адамша естіледі.", "Роботша емес."],
        text: "Ziz телефонмен тірі сөйлеседі — жауапты тыңдайды, нақтылайды, кезекте сіздің орныңызда күтеді және колл-центрдің дауыс мәзірінен өтеді.",
        list: ["Табиғи кідіріс пен әуен", "Нақтылау сұрақтарына жауап береді", "Қазақ және орыс тілдері", "Түсінбесе қайта сұрайды"],
      },
      {
        tag: "Ақылды форвард",
        heading: ["Жай ғана қайта жіберіңіз.", "Ziz не істеу керегін түсінеді."],
        text: "Шақыру, шот немесе хат-хабарды қайта жіберіңіз — Ziz мәнмәтінді түсінеді және сәйкес әрекетті өзі ұсынады. Өзі ештеңе істемейді — алдымен «иә» дейсіз бе деп сұрайды.",
        list: [
          "Іс-шараға шақыру → билет табады",
          "Күн немесе өтініш → еске салғыш қояды",
          "Кездесу туралы ұсыныс → уақытты келісуге көмектеседі",
          "Түсініксіз болса — қайта айтып, не көмек керегін сұрайды",
        ],
      },
      {
        tag: "Фото",
        heading: ["Фотоға түсіріңіз.", "Ziz біледі не істеу керек."],
        text: "Тауар, чек, тағам немесе банк көшірмесі — фото немесе PDF жіберіңіз. Ziz онда не екенін түсінеді және әрекет ұсынады.",
        list: [
          "Фотодағы тауар → моделін және қайдан алуға болатынын айтады",
          "Тағам → шамамен калориясын санайды",
          "Фонды алу, жазу, сапа → фотоны өңдейді",
          "Фото → Telegram стикерпагі",
          "Банк көшірмесі → шығынды санаттар бойынша талдайды",
        ],
      },
      {
        tag: "Жады және топтар",
        heading: ["Барлығын есте сақтайды,", "сіздің орныңызда."],
        text: "Істер тарихы, бару туралы еске салғыштар және бір хабарламамен болдырмау. Отбасылық немесе жұмыс чатында «Ziz, не өткізіп алдым?» деп сұраңыз — қысқа жинақ аласыз.",
        list: [
          "Бару туралы алдын ала еске салады",
          "Сіздің өтінішіңіз бойынша бронды болдырмайды",
          "Топ чатында өткізіп алғанның жинағы",
          "Не істегенінің тарихын көрсетеді",
        ],
      },
    ],
    mock: {
      call: {
        label: "Белсенді қоңырау",
        live: "Live",
        restName: "Жолақты мысық",
        restNum: "+7 701 *** **12",
        transcriptTag: "Транскрипт",
        zizLine: "Сәлеметсіз бе, төртеуге үстел брондауды қалаймын…",
        themLine: "Әрине! Терезе жанынан ба, әлде залдан ба?",
      },
      forward: {
        fwdTag: "Қайта жіберілген",
        fwdText: "«Сенбіде сағат 18:00-де Әселдің туған күніне барайық, „Сары шам“ мейрамханасы»",
        noteLabel: "Ziz",
        note: "Сенбіге, 17:30-ға жиналуға үлгеру үшін еске салғыш қойайын ба?",
        yes: "Иә, қой",
        no: "Қазір емес",
      },
      photo: { tag: "Фото алынды", result: "Vantex Runner 90", detail: "Бежевый · замша және торлы", action1: "Қайдан сатып алу", action2: "Ұқсас модельдер" },
      history: {
        header: "Істер тарихы",
        item1Name: "Жолақты мысық · 4 адам",
        item1Time: "Бүгін, 19:00",
        item2Name: "Орион · 2 билет",
        item2Time: "Ертең, 20:30",
        item3Name: "Отбасы чаты",
        item3Time: "Күндік жинақ",
        doneBadge: "Дайын",
        soonBadge: "Жақында",
        tile1Label: "іс",
        tile2Label: "болдырмау",
      },
    },
  },
  channels: {
    tag: "Арналар",
    heading: ["Сіз жазатын жерде", "өмір сүреді"],
    sub: "Ziz бір ғана — барлық жерде бірдей: мәнмәтінді есте сақтайды және кез келген арнада істі жалғастырады.",
    items: [
      { label: "Telegram", note: "Негізгі арна: карточкалар, батырмалар, фото және дауыс" },
      { label: "WhatsApp", note: "Досыңызға жазғандай жазыңыз — брон мен фото да солай жұмыс істейді" },
      { label: "iMessage", note: "Mac-ретранслятор арқылы, қосымша қолданбасыз" },
      { label: "Қолданба", note: "Чат, істер тарихы және файлдар өз интерфейсінде (тест)" },
      { label: "Mac", note: "Ziz компьютерге қосылып, күнделікті істе көмектеседі" },
      { label: "Windows", note: "Windows компьютеріне де дәл солай" },
    ],
  },
  cta: {
    tag: "Бастау",
    heading: "Бастауға дайынсыз ба?",
    sub: "«Сәлем» деп жазыңыз — Ziz неден бастауды өзі айтады.",
    button: "Ziz-ге Telegram-да жазу",
    note: "Қазір жабық тегін тест · Қазақстан. Қолжетімділік шектеулі болса, Ziz күту тізіміне өзі ұсынады және кезегіңіз келгенде хабарлайды.",
    privacyPrefix: "Ақша және карта деректері Ziz арқылы ешқашан өтпейді.",
    privacyLinkText: "Құпиялылық саясаты",
  },
  footer: {
    tagline: "Сіз үшін жазатын, қоңырау шалатын және есте сақтайтын жеке ЖИ-дос. Бір өтініш — және іс бітті.",
    productHeading: "Өнім",
    contactHeading: "Байланыс",
    links: { how: "Қалай жұмыс істейді", scenarios: "Сценарийлер", features: "Мүмкіндіктер", channels: "Арналар" },
    privacy: "Құпиялылық",
    rights: "Барлық құқықтар қорғалған.",
    madeIn: "Қазақстанда жасалған",
  },
  privacyPage: {
    back: "← Басты бетке",
    draftBadge: "Жоба",
    title: "Құпиялылық саясаты",
    intro: "Толық мәтін — пайдаланушы Ziz-пен чатта көретіндей.",
    languageNote: "Саясат мәтіні қазіргі уақытта тек орыс тілінде қолжетімді.",
  },
};

const en: Dictionary = {
  nav: { how: "How it works", scenarios: "Scenarios", features: "Features", channels: "Channels", ctaButton: "Message Ziz" },
  hero: {
    badgePill: "Beta",
    badgeText: "closed beta right now · Kazakhstan",
    chat: {
      contactName: "Ziz",
      userMsg: "Book a table for four at Striped Cat, today at 7 PM",
      typingLabel: "typing…",
      ziz1: "Found Striped Cat on Kunayev St. Messaging the host on WhatsApp — I'll confirm once they reply.",
      statusLabel: "Talking to the venue · usually under 15 min",
      ziz2: "Done! Table for 4, today at 7 PM. One word cancels it.",
    },
    heading: ["Say what you need.", "Ziz gets it done."],
    sub: "Books tables, makes calls, searches and remembers for you — right in Telegram, WhatsApp or iMessage. Nothing gets sent or paid for without your explicit yes.",
    ctaPrimary: "Message on Telegram",
    ctaSecondary: "How it works",
  },
  ticker: [
    "Movies & events",
    "Restaurants & bookings",
    "Reminders & briefings",
    "Gmail & Calendar",
    "Classroom & Platonus",
    "Docs & slides",
    "Flight tickets",
    "Photos & stickers",
    "Group chats",
  ],
  how: {
    tag: "How it works",
    heading: ["Three steps", "to a finished task"],
    sub: "No long forms, no setup. Just write what you need — like a message to a friend.",
    steps: [
      { title: "Say it plainly", text: "\"Find mom a good doctor for tomorrow\" is already enough — no forms, no settings." },
      { title: "Ziz takes the routine", text: "Searches, writes and calls while you get on with your day — and doesn't drop the task after two days." },
      { title: "You say yes", text: "Messages, bookings, calls and payments happen only after your explicit confirmation. No surprises." },
    ],
  },
  scenarios: {
    tag: "Scenarios",
    heading: ["One message —", "job done"],
    sub: "Six real things Ziz does right now — no abstractions.",
    items: [
      {
        title: "Movies & events",
        msg: "\"Get two tickets for the new movie, Saturday evening\"",
        did: "Found a showtime and seats, sent a payment link — you pay yourself, one tap.",
      },
      {
        title: "Restaurants & bookings",
        msg: "\"Book a table for four at Striped Cat, today at 7 PM\"",
        did: "Messaged the host on WhatsApp (or called), confirmed the booking and let you know it's set.",
      },
      {
        title: "Reminders & briefings",
        msg: "\"Remind me about the dentist Friday at 10:30. And send me a morning briefing\"",
        did: "Set the reminder and turned on the morning briefing: weather, exchange rate, today's tasks — one message.",
      },
      {
        title: "Gmail, Calendar, school",
        msg: "\"Anything new from my professor, and what deadlines do I have this week?\"",
        did: "Checked mail, calendar, Classroom and Platonus — put together a short summary of deadlines and events.",
      },
      {
        title: "Documents & slides",
        msg: "\"Make a deck on the coffee shop market in Astana. And a report from the template on my desktop\"",
        did: "Built a deck with facts and sources, and the report from your own template. File and link, straight to chat.",
      },
      {
        title: "Flight tickets",
        msg: "\"Find flights Astana–Almaty under 20,000 this weekend\"",
        did: "Found and compared options, set up price tracking — it'll message you if it gets cheaper.",
      },
    ],
  },
  features: {
    tag: "Features",
    heading: ["Does by hand", "what you'd do yourself"],
    rows: [
      {
        tag: "Voice",
        heading: ["Sounds human.", "Not like a robot."],
        text: "Ziz holds a real phone conversation — listens, asks follow-ups, waits on hold instead of you, and gets through the call center's voice menu.",
        list: ["Natural pauses and intonation", "Answers clarifying questions", "Kazakh and Russian", "Asks again if it didn't understand"],
      },
      {
        tag: "Smart forwarding",
        heading: ["Just forward it.", "Ziz figures out what to do."],
        text: "Forward an invite, a bill or a conversation — Ziz reads the context and suggests the right action on its own. It never acts alone — it asks yes first.",
        list: [
          "An event invite → finds tickets",
          "A date or request → sets a reminder",
          "A plan to meet up → helps settle on a time",
          "Unclear? → it recaps and asks how to help",
        ],
      },
      {
        tag: "Photos",
        heading: ["Snap a photo.", "Ziz handles it."],
        text: "A product, a receipt, a plate of food or a bank statement — just send a photo or a PDF. Ziz figures out what it is and offers an action.",
        list: [
          "A product photo → tells you the model and where to buy it",
          "Food → estimates calories",
          "Remove background, add a caption, improve quality → edits the photo",
          "A photo → a Telegram sticker pack",
          "A bank statement PDF → breaks spending down by category",
        ],
      },
      {
        tag: "Memory & groups",
        heading: ["Remembers everything,", "so you don't have to."],
        text: "A history of every task, reminders ahead of appointments, and cancel with one message. In a family or work group chat, just ask \"Ziz, what did I miss?\" for a summary.",
        list: ["Reminds you ahead of a visit", "Cancels a booking on request", "A catch-up summary in group chats", "Shows the history of what it's done"],
      },
    ],
    mock: {
      call: {
        label: "Active call",
        live: "Live",
        restName: "Striped Cat",
        restNum: "+7 701 *** **12",
        transcriptTag: "Transcript",
        zizLine: "Hi, I'd like to book a table for four…",
        themLine: "Of course! By the window or in the main room?",
      },
      forward: {
        fwdTag: "Forwarded",
        fwdText: "\"Let's go to Asel's birthday Saturday at 6 PM, Yellow Lantern restaurant\"",
        noteLabel: "Ziz",
        note: "Want me to set a reminder for Saturday at 5:30 so you have time to get ready?",
        yes: "Yes, set it",
        no: "Not now",
      },
      photo: { tag: "Photo received", result: "Vantex Runner 90", detail: "Beige · suede and mesh", action1: "Where to buy", action2: "Similar models" },
      history: {
        header: "Task history",
        item1Name: "Striped Cat · 4 people",
        item1Time: "Today, 7:00 PM",
        item2Name: "Orion · 2 tickets",
        item2Time: "Tomorrow, 8:30 PM",
        item3Name: "Family chat",
        item3Time: "Daily catch-up",
        doneBadge: "Done",
        soonBadge: "Soon",
        tile1Label: "tasks",
        tile2Label: "cancelled",
      },
    },
  },
  channels: {
    tag: "Channels",
    heading: ["Lives wherever", "you write"],
    sub: "One Ziz, the same everywhere: it keeps context and carries a task across any channel.",
    items: [
      { label: "Telegram", note: "The main channel: cards, buttons, photos and voice" },
      { label: "WhatsApp", note: "Write like you would to a friend — bookings and photos work the same" },
      { label: "iMessage", note: "Via a Mac relay — no extra apps needed" },
      { label: "Mobile app", note: "Chat, task history and files in its own interface (beta)" },
      { label: "Mac", note: "Ziz can connect to your computer and help with routine tasks" },
      { label: "Windows", note: "The same for a Windows computer" },
    ],
  },
  cta: {
    tag: "Get started",
    heading: "Ready to start?",
    sub: "Write \"hi\" — Ziz will suggest where to begin.",
    button: "Message Ziz on Telegram",
    note: "Closed free beta right now · Kazakhstan. If access is limited, Ziz will offer you a spot on the waitlist and let you know when it's your turn.",
    privacyPrefix: "Money and card details never pass through Ziz.",
    privacyLinkText: "Privacy policy",
  },
  footer: {
    tagline: "A personal AI friend that writes, calls and remembers for you. One request, and it's done.",
    productHeading: "Product",
    contactHeading: "Contact",
    links: { how: "How it works", scenarios: "Scenarios", features: "Features", channels: "Channels" },
    privacy: "Privacy",
    rights: "All rights reserved.",
    madeIn: "Made in Kazakhstan",
  },
  privacyPage: {
    back: "← Back home",
    draftBadge: "Draft",
    title: "Privacy policy",
    intro: "The full text, exactly as a user sees it in a chat with Ziz.",
    languageNote: "The policy text is currently available in Russian only.",
  },
};

export const dictionaries: Record<Lang, Dictionary> = { ru, kk, en };
export const LANG_LABELS: Record<Lang, string> = { ru: "РУС", kk: "ҚАЗ", en: "ENG" };
const LANGS: Lang[] = ["ru", "kk", "en"];

type I18nContextValue = { lang: Lang; setLang: (lang: Lang) => void; t: Dictionary };

const I18nContext = createContext<I18nContextValue | null>(null);

const STORAGE_KEY = "ziz-lang";

export function I18nProvider({ children }: { children: React.ReactNode }) {
  const [lang, setLangState] = useState<Lang>("ru");

  useEffect(() => {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (stored && LANGS.includes(stored as Lang)) {
      setLangState(stored as Lang);
    }
  }, []);

  useEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);

  const setLang = (next: Lang) => {
    setLangState(next);
    window.localStorage.setItem(STORAGE_KEY, next);
  };

  const value = useMemo(() => ({ lang, setLang, t: dictionaries[lang] }), [lang]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n() {
  const ctx = useContext(I18nContext);
  if (!ctx) throw new Error("useI18n must be used inside I18nProvider");
  return ctx;
}

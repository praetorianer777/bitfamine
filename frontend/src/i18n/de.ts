import type { Messages } from "./en";

export const de: Messages = {
  app: {
    name: "Bit Famine",
    tagline: "Das Strategiespiel zur Speicherknappheit",
    loading: "Lädt …",
  },
  nav: {
    rounds: "Runden",
    adminRounds: "Runden (Admin)",
    invites: "Einladungen",
    logout: "Abmelden",
    language: "Sprache",
  },
  login: {
    title: "Anmelden",
    login: "Login",
    password: "Passwort",
    submit: "Anmelden",
    inviteOnly:
      "Bit Famine ist nur auf Einladung spielbar. Frag eine Person mit Adminrechten nach einem Link.",
  },
  register: {
    title: "Bei Bit Famine einsteigen",
    intro: "Diese Einladung ist für dich. Wähle einen Login und ein Passwort.",
    loginHint: "3–32 Zeichen: Buchstaben, Ziffern, '.', '_' oder '-'.",
    passwordHint: "Mindestens 10 Zeichen.",
    passwordRepeat: "Passwort wiederholen",
    submit: "Konto anlegen",
    invalidTitle: "Diese Einladung funktioniert nicht",
    invalidText:
      "Der Link ist ungültig, abgelaufen oder wurde schon benutzt. Frag nach einem neuen.",
  },
  home: {
    welcome: "Willkommen, {login}.",
    intro:
      "Speicherchips sind knapp. Baue Fabs, teste Wafer, handle an der Börse und halte länger durch als die Konkurrenz.",
    noRounds:
      "Noch ist keine Runde offen. Die Fabs sind kalt und die Hyperscaler ausnahmsweise geduldig.",
  },
  invites: {
    title: "Einladungen",
    note: "Für wen ist sie?",
    notePlaceholder: "z. B. Bob aus dem Büro",
    create: "Einladungslink erstellen",
    created: "Neuer Einladungslink (wird nur einmal angezeigt):",
    copy: "Kopieren",
    copied: "Kopiert",
    recent: "Letzte Einladungen",
    empty: "Noch keine Einladungen.",
    colNote: "Für",
    colCreated: "Erstellt",
    colStatus: "Status",
    usedBy: "benutzt von {login}",
    expired: "abgelaufen",
    open: "offen bis {date}",
    admin: "Admin",
  },
  notFound: {
    title: "Seite nicht gefunden",
    back: "Zurück zum Start",
  },
  errors: {
    network: "Der Server ist nicht erreichbar. Prüfe deine Verbindung.",
    internal: "Auf dem Server ist etwas schiefgegangen. Bitte versuch es noch einmal.",
    bad_request: "Die Anfrage war fehlerhaft.",
    login_required: "Bitte melde dich an.",
    admin_required: "Das dürfen nur Admins.",
    wrong_credentials: "Login oder Passwort ist falsch.",
    invite_invalid: "Dieser Einladungslink ist ungültig, abgelaufen oder schon benutzt.",
    invalid_login: "Der Login braucht 3–32 Zeichen: Buchstaben, Ziffern, '.', '_' oder '-'.",
    password_length: "Passwörter müssen mindestens 10 Zeichen lang sein.",
    password_mismatch: "Die Passwörter stimmen nicht überein.",
    login_taken: "Dieser Login ist schon vergeben.",
    invalid_locale: "Diese Sprache gibt es nicht.",
    note_too_long: "Die Notiz ist zu lang (höchstens 100 Zeichen).",
    unknown: "Abgelehnt: {code}.",
  },
};

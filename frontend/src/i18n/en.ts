export const en = {
  app: {
    name: "Bit Famine",
    tagline: "The memory shortage strategy game",
    loading: "Loading…",
  },
  nav: {
    rounds: "Rounds",
    adminRounds: "Rounds (admin)",
    invites: "Invites",
    logout: "Log out",
    language: "Language",
  },
  login: {
    title: "Log in",
    login: "Login",
    password: "Password",
    submit: "Log in",
    inviteOnly: "Bit Famine is invite-only. Ask a player with admin rights for a link.",
  },
  register: {
    title: "Join Bit Famine",
    intro: "This invite is for you. Choose a login and a password.",
    loginHint: "3–32 characters: letters, digits, '.', '_' or '-'.",
    passwordHint: "At least 10 characters.",
    passwordRepeat: "Repeat password",
    submit: "Create account",
    invalidTitle: "This invite does not work",
    invalidText: "The link is invalid, has expired or has already been used. Ask for a new one.",
  },
  home: {
    welcome: "Welcome, {login}.",
    intro:
      "Memory chips are scarce. Build fabs, test wafers, trade on the exchange and outlast your rivals.",
    noRounds:
      "No round is open yet. The fabs are cold and the hyperscalers are, for once, patient.",
  },
  invites: {
    title: "Invites",
    note: "Who is it for?",
    notePlaceholder: "e.g. Bob from the office",
    create: "Create invite link",
    created: "New invite link (only shown once):",
    copy: "Copy",
    copied: "Copied",
    recent: "Recent invites",
    empty: "No invites yet.",
    colNote: "For",
    colCreated: "Created",
    colStatus: "Status",
    usedBy: "used by {login}",
    expired: "expired",
    open: "open until {date}",
    admin: "admin",
  },
  notFound: {
    title: "Page not found",
    back: "Back to the start",
  },
  errors: {
    network: "The server cannot be reached. Check your connection.",
    internal: "Something went wrong on the server. Please try again.",
    bad_request: "The request was malformed.",
    login_required: "Please log in.",
    admin_required: "Only admins can do that.",
    wrong_credentials: "Wrong login or password.",
    invite_invalid: "This invite link is invalid, expired or already used.",
    invalid_login: "Login must be 3–32 characters: letters, digits, '.', '_' or '-'.",
    password_length: "Passwords must be at least 10 characters long.",
    password_mismatch: "The passwords do not match.",
    login_taken: "That login is already taken.",
    invalid_locale: "That language is not available.",
    note_too_long: "The note is too long (at most 100 characters).",
    unknown: "Refused: {code}.",
  },
};

type Shape<T> = { [K in keyof T]: T[K] extends string ? string : Shape<T[K]> };

export type Messages = Shape<typeof en>;

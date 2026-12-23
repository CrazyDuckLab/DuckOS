import type { Locale } from "./messages";

const en = {
  preferences: "Display preferences",
  language: "Language",
  theme: "Theme",
  system: "System",
  light: "Light",
  dark: "Dark",
  tagline: "YOUR NETWORK. CLEARLY.",
  eyebrow: "YOUR NETWORK. YOUR CONTROL.",
  enrollHeading: "Make it yours.",
  loginHeading: "Welcome back.",
  privacy: "Private by design.",
  enrollIntro:
    "Create the first Owner account on this installation. No default password. No external identity provider.",
  loginIntro:
    "Sign in with your local DuckOS account. Permissions are enforced by the backend for every operation.",
  caption: "Configuration changes remain protected by separate safety gates.",
  enrollLabel: "FIRST-RUN ENROLLMENT",
  loginLabel: "LOCAL ACCOUNT",
  enrollTitle: "Create your Owner",
  loginTitle: "Sign in to DuckOS",
  bootstrap: "Installation bootstrap token",
  username: "Username",
  password: "Password",
  confirm: "Confirm password",
  passwordHelp:
    "Use a unique passphrase of 15–128 characters. Enrollment closes permanently after the first Owner is created.",
  authenticating: "Authenticating…",
  createOwner: "Create Owner & sign in",
  openWorkspace: "Open workspace",
  sessionHelp:
    "Your session is stored in this tab. It expires after 30 minutes of inactivity. Sign out before leaving a shared computer.",
  tooManyAttempts: "Too many attempts. Wait a minute and try again.",
  invalidCredentials: "Credentials are invalid or the session expired.",
  forbidden: "Enrollment is closed or this operation is not permitted.",
  requestRejected:
    "Request rejected. Check your input; passwords require 15–128 characters. If the error persists, inspect the local identity service.",
  passwordMismatch: "Passwords do not match.",
  invalidUsername:
    "Username must start with a lowercase letter and contain only lowercase letters, digits, dots, underscores or dashes (1–48 characters).",
  invalidResponse: "Invalid authentication response.",
  unavailable: "Authentication unavailable.",
} as const;

type LoginMessages = Record<keyof typeof en, string>;

export const loginMessages = {
  en,
  ru: {
    preferences: "Настройки отображения",
    language: "Язык",
    theme: "Тема",
    system: "Системная",
    light: "Светлая",
    dark: "Тёмная",
    tagline: "ВАША СЕТЬ. БЕЗ ЛИШНЕГО ШУМА.",
    eyebrow: "ВЫ УПРАВЛЯЕТЕ СВОЕЙ СЕТЬЮ",
    enrollHeading: "Настройте DuckOS.",
    loginHeading: "С возвращением.",
    privacy: "Приватность по умолчанию.",
    enrollIntro:
      "Создайте первую учётную запись владельца на этом устройстве. В DuckOS нет стандартного пароля. Внешняя служба входа не нужна.",
    loginIntro:
      "Войдите с локальной учётной записью DuckOS. Сервер проверяет ваши права при каждом действии.",
    caption:
      "Перед применением настроек DuckOS отдельно проверяет безопасность изменений.",
    enrollLabel: "ПЕРВАЯ НАСТРОЙКА",
    loginLabel: "ЛОКАЛЬНАЯ УЧЁТНАЯ ЗАПИСЬ",
    enrollTitle: "Учётная запись владельца",
    loginTitle: "Вход в DuckOS",
    bootstrap: "Токен первой настройки",
    username: "Имя пользователя",
    password: "Пароль",
    confirm: "Повторите пароль",
    passwordHelp:
      "Задайте уникальный пароль длиной от 15 до 128 символов. После создания первой учётной записи владельца регистрация закроется навсегда.",
    authenticating: "Проверяем данные…",
    createOwner: "Создать и войти",
    openWorkspace: "Войти в панель",
    sessionHelp:
      "Сеанс действует в этой вкладке и завершается после 30 минут бездействия. Если за компьютером работают другие люди, выйдите из учётной записи перед уходом.",
    tooManyAttempts: "Слишком много попыток. Повторите через минуту.",
    invalidCredentials:
      "Неверные данные для входа или истёк срок действия сеанса.",
    forbidden: "Регистрация закрыта или у вас нет прав на это действие.",
    requestRejected:
      "Запрос отклонён. Проверьте введённые данные. Длина пароля — от 15 до 128 символов. Если ошибка повторится, проверьте локальную службу входа.",
    passwordMismatch: "Пароли не совпадают.",
    invalidUsername:
      "Введите от 1 до 48 символов. Начните со строчной латинской буквы. Дальше можно использовать строчные латинские буквы, цифры, точку, подчёркивание и дефис.",
    invalidResponse: "Служба входа вернула некорректный ответ.",
    unavailable: "Служба входа недоступна.",
  },
  de: {
    preferences: "Anzeigeeinstellungen",
    language: "Sprache",
    theme: "Design",
    system: "System",
    light: "Hell",
    dark: "Dunkel",
    tagline: "IHR NETZWERK. KLAR.",
    eyebrow: "IHR NETZWERK. SIE BESTIMMEN.",
    enrollHeading: "DuckOS einrichten.",
    loginHeading: "Willkommen zurück.",
    privacy: "Privat von Anfang an.",
    enrollIntro:
      "Legen Sie das erste Inhaberkonto auf diesem Gerät an. Es gibt kein Standardpasswort. Sie brauchen keinen externen Anmeldedienst.",
    loginIntro:
      "Melden Sie sich mit Ihrem lokalen DuckOS-Konto an. Der Server prüft Ihre Rechte bei jeder Aktion.",
    caption:
      "Für Änderungen an der Konfiguration gelten zusätzliche Sicherheitsprüfungen.",
    enrollLabel: "ERSTEINRICHTUNG",
    loginLabel: "LOKALES KONTO",
    enrollTitle: "Inhaberkonto anlegen",
    loginTitle: "Bei DuckOS anmelden",
    bootstrap: "Token für die Ersteinrichtung",
    username: "Benutzername",
    password: "Passwort",
    confirm: "Passwort wiederholen",
    passwordHelp:
      "Verwenden Sie ein eigenes Passwort mit 15–128 Zeichen nur für DuckOS. Nach dem Anlegen des ersten Inhaberkontos wird die Registrierung dauerhaft geschlossen.",
    authenticating: "Anmeldung läuft…",
    createOwner: "Anlegen und anmelden",
    openWorkspace: "Arbeitsbereich öffnen",
    sessionHelp:
      "Die Sitzung gilt in diesem Tab und endet nach 30 Minuten Inaktivität. Melden Sie sich an einem gemeinsam genutzten Computer ab, bevor Sie gehen.",
    tooManyAttempts:
      "Zu viele Versuche. Bitte versuchen Sie es in einer Minute erneut.",
    invalidCredentials:
      "Die Anmeldedaten sind falsch oder die Sitzung ist abgelaufen.",
    forbidden:
      "Die Registrierung ist geschlossen oder Ihnen fehlt die Berechtigung für diese Aktion.",
    requestRejected:
      "Anfrage abgelehnt. Prüfen Sie Ihre Eingaben. Das Passwort muss 15–128 Zeichen lang sein. Bleibt der Fehler bestehen, prüfen Sie den lokalen Anmeldedienst.",
    passwordMismatch: "Die Passwörter stimmen nicht überein.",
    invalidUsername:
      "Der Benutzername muss mit einem Kleinbuchstaben (a–z) beginnen. Erlaubt sind 1–48 Zeichen aus a–z, Ziffern, Punkten, Unterstrichen und Bindestrichen.",
    invalidResponse: "Ungültige Antwort vom Anmeldedienst.",
    unavailable: "Der Anmeldedienst ist nicht erreichbar.",
  },
  es: {
    preferences: "Preferencias de pantalla",
    language: "Idioma",
    theme: "Tema",
    system: "Sistema",
    light: "Claro",
    dark: "Oscuro",
    tagline: "TU RED. CLARA.",
    eyebrow: "TU RED. TÚ DECIDES.",
    enrollHeading: "Configura DuckOS.",
    loginHeading: "De vuelta en DuckOS.",
    privacy: "Privacidad desde el inicio.",
    enrollIntro:
      "Crea la primera cuenta de propietario en este dispositivo. No hay contraseña predeterminada ni hace falta un servicio externo de identificación.",
    loginIntro:
      "Inicia sesión con tu cuenta local de DuckOS. El servidor comprueba tus permisos en cada operación.",
    caption:
      "Los cambios de configuración pasan por controles de seguridad adicionales.",
    enrollLabel: "CONFIGURACIÓN INICIAL",
    loginLabel: "CUENTA LOCAL",
    enrollTitle: "Crear cuenta de propietario",
    loginTitle: "Iniciar sesión en DuckOS",
    bootstrap: "Token de configuración inicial",
    username: "Usuario",
    password: "Contraseña",
    confirm: "Repite la contraseña",
    passwordHelp:
      "Usa una contraseña única de 15 a 128 caracteres. El registro se cerrará de forma permanente al crear la primera cuenta de propietario.",
    authenticating: "Verificando…",
    createOwner: "Crear cuenta y entrar",
    openWorkspace: "Abrir el panel",
    sessionHelp:
      "La sesión se guarda en esta pestaña y caduca tras 30 minutos de inactividad. Si compartes el equipo, cierra la sesión antes de irte.",
    tooManyAttempts:
      "Demasiados intentos. Espera un minuto y vuelve a intentarlo.",
    invalidCredentials:
      "Los datos de acceso son incorrectos o la sesión ha caducado.",
    forbidden:
      "El registro está cerrado o no tienes permiso para realizar esta acción.",
    requestRejected:
      "Solicitud rechazada. Revisa los datos. La contraseña debe tener entre 15 y 128 caracteres. Si el error persiste, comprueba el servicio local de autenticación.",
    passwordMismatch: "Las contraseñas no coinciden.",
    invalidUsername:
      "Usa de 1 a 48 caracteres y empieza por una letra. Solo se admiten minúsculas (a–z), números, puntos, guiones y guiones bajos.",
    invalidResponse:
      "El servicio de autenticación devolvió una respuesta no válida.",
    unavailable: "El servicio de autenticación no está disponible.",
  },
} as const satisfies Record<Locale, LoginMessages>;

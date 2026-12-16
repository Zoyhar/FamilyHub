import type { MessageKey } from './index.svelte';

export const fr: Record<MessageKey, string> = {
	'app.name': 'FamilyHub',
	'app.tagline': 'Agenda, listes et famille au même endroit',

	'greeting.morning': 'Bonjour {name}',
	'greeting.afternoon': 'Bonjour {name}',
	'greeting.evening': 'Bonsoir {name}',
	'greeting.anonymous': 'Bienvenue',

	'nav.home': 'Accueil',
	'nav.calendar': 'Agenda',
	'nav.lists': 'Listes',
	'nav.members': 'Membres',
	'nav.settings': 'Réglages',

	'module.calendar.description': 'Événements partagés et personnels, rappels, lieux',
	'module.lists.description': 'Courses, tâches et listes de cadeaux',
	'module.members.description': 'Foyers, groupes et anniversaires',
	'module.comingSoon': 'Bientôt disponible',

	'status.offline': 'Vous êtes hors ligne. Affichage des dernières données connues.',
	'status.loading': 'Chargement…',
	'status.error': 'Une erreur est survenue. Veuillez réessayer.',
	'status.retry': 'Réessayer',
	'session.expired': 'Votre session a expiré.',
	'session.signIn': 'Se reconnecter',
	'update.available': 'Une nouvelle version est disponible.',
	'update.reload': 'Recharger',

	'install.title': 'Installer FamilyHub',
	'install.ios':
		'Touchez le bouton Partager, puis « Sur l’écran d’accueil » pour recevoir les notifications et utiliser l’app hors ligne.',
	'install.dismiss': 'Plus tard',

	'settings.title': 'Réglages',
	'settings.language': 'Langue',
	'settings.language.device': 'Comme l’appareil',
	'settings.account': 'Compte',
	'settings.signedInAs': 'Connecté en tant que {email}',
	'settings.version': 'Version {version}',
	'settings.saved': 'Enregistré',

	'locale.fr': 'Français',
	'locale.en': 'English'
};

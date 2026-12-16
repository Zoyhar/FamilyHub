# FamilyHub

*[English version](README.md)*

Un organisateur familial auto-hébergé — agendas, listes et membres partagés entre plusieurs foyers — sous forme d’application web installable (PWA), utilisable hors ligne, en français et en anglais. Elle tourne dans un seul petit conteneur Docker sur un NAS, derrière Cloudflare Tunnel et Cloudflare Access.

> **État :** jalon 0 (fondations). La connexion, la coquille de l’application, le choix de la langue et le mode hors ligne fonctionnent ; agenda, listes et membres arrivent aux jalons suivants.

## Fonctionnalités prévues (v1)

- **Membres** — plusieurs foyers, groupes entre foyers, accès sur invitation, profils gérés pour les enfants, anniversaires partagés avec rappels.
- **Agenda** — agendas partagés et personnels, événements récurrents, participants, visibilité par événement, lieux Google Maps, rappels par personne, photos et commentaires.
- **Listes** — tâches, courses et listes de cadeaux (réservations cachées au destinataire), avec les mêmes options de visibilité, photos et commentaires.
- **Hors ligne d’abord** — l’application s’ouvre et affiche les dernières données connues sans réseau ; les modifications se synchronisent au retour de la connexion.

## Installation

Le guide complet (Cloudflare et NAS) est dans **[docs/deployment.md](docs/deployment.md)** (en anglais). En résumé : téléchargez `deploy/docker-compose.yml` et `deploy/.env.example` (renommé en `.env`), complétez `.env`, puis `docker compose up -d`.

## Développement

Prérequis : Go 1.24+, Node 22+, pnpm 10. Voir la section *Develop* du [README anglais](README.md#develop).

## Licence

[MIT](LICENSE)

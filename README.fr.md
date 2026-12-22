# FamilyHub

*[English version](README.md)*

Un organisateur familial auto-hébergé : agendas, listes et membres partagés entre plusieurs foyers. C’est une application web installable (PWA), utilisable hors ligne, en français et en anglais. Elle tourne dans un seul petit conteneur Docker sur un NAS, derrière Cloudflare Tunnel et Cloudflare Access.

![Accueil, vue du mois, liste des événements et liste de cadeaux](docs/images/screenshots.jpg)

## Fonctionnalités

- **Membres :** plusieurs foyers, groupes entre foyers, accès uniquement sur invitation, profils pour les enfants sans compte, anniversaires partagés avec les personnes de votre choix.
- **Agenda :** calendriers partagés et personnels, événements récurrents (une date, à partir d’une date, ou tous), participants, visibilité par événement, lieux avec un lien Google Maps, photos et commentaires.
- **Listes :** tâches avec un responsable et une échéance, courses, et listes de cadeaux dont le destinataire ne voit jamais les réservations.
- **Notifications :** les rappels de chacun, les événements déplacés ou annulés, les tâches, les anniversaires, et des heures calmes. Elles passent par le service de notification du navigateur, chiffrées de bout en bout.
- **Hors ligne d’abord :** tout s’ouvre sans réseau, modifications comprises ; elles se synchronisent quand le téléphone retrouve la connexion.
- **Chez vous :** un conteneur et un dossier sur votre propre serveur, des sauvegardes chaque nuit, aucun pistage, aucun compte ailleurs que chez Cloudflare.

Ce que l’application ne fait pas : pas de flux d’agenda pour d’autres applications (ICS), pas d’import depuis d’autres organiseurs, pas d’autre connexion que Cloudflare Access.

## Installation

Il vous faut une machine qui fait tourner Docker (un NAS convient), un domaine géré par Cloudflare et l’offre gratuite Cloudflare Zero Trust (jusqu’à 50 personnes qui se connectent).

Le guide complet est **[docs/deployment.md](docs/deployment.md)** (en anglais) : Cloudflare, NAS, invitations, recherche d’adresses, notifications, sauvegardes, mises à jour. En résumé :

```sh
mkdir familyhub && cd familyhub
curl -O https://raw.githubusercontent.com/Zoyhar/FamilyHub/main/deploy/docker-compose.yml
curl -o .env https://raw.githubusercontent.com/Zoyhar/FamilyHub/main/deploy/.env.example
mkdir -m 700 data
# complétez .env, puis
docker compose up -d
```

Toutes les variables sont décrites dans le [README anglais](README.md#configuration).

**Sauvegardes :** chaque nuit, FamilyHub copie sa base de données et ses photos dans `data/backups`. Copiez ce dossier sur un autre appareil : sur le même disque, il protège des erreurs, pas d’une panne ni d’un vol. Pour restaurer, voir [docs/deployment.md §8](docs/deployment.md#8-backups).

## Pour aller plus loin

- [docs/architecture.md](docs/architecture.md) : fonctionnement et choix techniques (en anglais)
- [docs/security.md](docs/security.md) : ce qui protège vos données, et ce qui ne les protège pas (en anglais)
- [README anglais](README.md#develop) : développement

Les tickets et pull requests sont les bienvenus, en français ou en anglais. Signalez les problèmes de sécurité [en privé](SECURITY.md).

## Licence

[MIT](LICENSE)

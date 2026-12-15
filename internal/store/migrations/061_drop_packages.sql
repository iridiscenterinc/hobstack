-- Community packages were removed (the Gallery keeps only mods): their tables go away.
DROP INDEX IF EXISTS project_packages_project;
DROP INDEX IF EXISTS project_packages_package;
DROP INDEX IF EXISTS published_packages_project;
DROP TABLE IF EXISTS project_packages;
DROP TABLE IF EXISTS published_packages;
DROP TABLE IF EXISTS packages;

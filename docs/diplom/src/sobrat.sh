#!/bin/sh
# Пересчитать главы 5 и 6, перерисовать рисунки и собрать записку (DOCX и PDF).
set -e
cd "$(dirname "$0")"
python3 raschet.py
python3 risunki.py
python3 sobrat.py

@echo off
cd /d "%~dp0"
echo Avvio Dens Server (DEV) su http://localhost:8090 ...
start "" http://localhost:8090
bin\dens.exe serve --mode=dev --port=8090 --apps=examples\webapps
pause

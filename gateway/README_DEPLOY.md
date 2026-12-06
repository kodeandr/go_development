# Учебный стенд на виртуальной машине

Пример рассчитан на Ubuntu 24.04, 2 vCPU, 2 ГБ RAM и доступ по SSH.
Gateway доступен с компьютера проверяющего через SSH-туннель.

```bash
ssh ubuntu@VM_IP
sudo apt update
sudo apt install -y docker.io docker-compose-v2 git
sudo systemctl enable --now docker
sudo docker compose version
git clone --branch homework-12 https://github.com/kodeandr/go_development.git cashcraft
cd cashcraft
cp .env.example .env
nano .env
```

Задайте пароль `POSTGRES_PASSWORD` в `.env`. Затем запустите Compose.

```bash
sudo env GATEWAY_HOST_PORT=18080 docker compose up -d --build --wait
sudo docker compose ps -a
sudo docker compose logs migrate ledger gateway
```

Goose применится внутри Compose. У `migrate` ожидается `Exited (0)`,
у Gateway — `healthy`. В правилах сети ВМ разрешите входящий SSH с адреса
проверяющего. Из локального терминала откройте туннель.

```bash
ssh -N -L 18080:127.0.0.1:18080 ubuntu@VM_IP
```

В соседнем терминале проверьте API через туннель.

```bash
curl -fsS http://127.0.0.1:18080/ping
curl -fsS http://127.0.0.1:18080/ready
curl -fsS http://127.0.0.1:18080/api/transactions
```

Выполните `sudo docker compose down` на ВМ для остановки с сохранением данных.

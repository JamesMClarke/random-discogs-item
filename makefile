# Makefile
make:
	go build .

run:
	go run .

runDebug:
	DEBUG=true go run .

install:
	go install .

clean:
	rm -f random-discogs-item

docker-build:
	docker build -t random-discogs-item .

docker-run:
	docker run --rm -p 8080:8080 --env-file .env random-discogs-item

up:
	docker compose up --build

down:
	docker compose down

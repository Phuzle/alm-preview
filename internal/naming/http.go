package naming

// nonHTTPPorts are the usual ports of servers that don't speak HTTP:
// databases, caches and queues. A service on one of these has no address
// to open in a browser; it's reached over Docker's network only. Ports
// where HTTP is common (9000 for MinIO, 8080, 3000…) aren't here.
var nonHTTPPorts = map[int]bool{
	5432:  true, // PostgreSQL
	3306:  true, // MySQL, MariaDB
	27017: true, // MongoDB
	6379:  true, // Redis, Valkey
	11211: true, // Memcached
	5672:  true, // RabbitMQ (AMQP)
	9092:  true, // Kafka
	1433:  true, // SQL Server
	1521:  true, // Oracle
	9042:  true, // Cassandra
	4222:  true, // NATS
	2181:  true, // ZooKeeper
	1025:  true, // SMTP (Mailpit, MailHog)
	25:    true, // SMTP
	6650:  true, // Pulsar
	7687:  true, // Neo4j (Bolt)
	26257: true, // CockroachDB (SQL)
}

// SpeaksHTTP says whether a service answers HTTP, so its address is worth
// showing: yes when its manifest sets http_check, no on a well-known
// non-HTTP port, yes otherwise.
func SpeaksHTTP(port int, httpCheck bool) bool {
	return httpCheck || !nonHTTPPorts[port]
}

package ports

// service names one well-known TCP service.
type service struct {
	port int
	name string
}

// commonServices lists frequently used TCP services, most common first.
var commonServices = []service{
	{80, "HTTP"}, {443, "HTTPS"}, {22, "SSH"}, {21, "FTP"}, {25, "SMTP"},
	{3389, "Remote Desktop"}, {110, "POP3"}, {445, "SMB file sharing"},
	{139, "NetBIOS session"}, {143, "IMAP"}, {53, "DNS"}, {135, "Windows RPC"},
	{3306, "MySQL"}, {8080, "HTTP alternate"}, {1723, "PPTP VPN"},
	{111, "RPC portmapper"}, {995, "POP3 over TLS"}, {993, "IMAP over TLS"},
	{5900, "VNC"}, {587, "SMTP submission"}, {23, "Telnet"},
	{8443, "HTTPS alternate"}, {8000, "HTTP development"}, {8888, "HTTP alternate"},
	{5432, "PostgreSQL"}, {1433, "SQL Server"}, {6379, "Redis"}, {27017, "MongoDB"},
	{1521, "Oracle database"}, {389, "LDAP"}, {636, "LDAP over TLS"},
	{465, "SMTP over TLS"}, {514, "Remote shell"}, {515, "Printer (LPD)"},
	{548, "Apple file sharing"}, {554, "RTSP streaming"}, {631, "Printing (IPP)"},
	{873, "rsync"}, {902, "VMware"}, {990, "FTP over TLS"}, {1080, "SOCKS proxy"},
	{1883, "MQTT"}, {2049, "NFS"}, {2375, "Docker API"}, {3000, "HTTP development"},
	{3128, "Squid proxy"}, {5000, "HTTP development"}, {5060, "SIP"},
	{5357, "Windows device discovery"}, {5672, "RabbitMQ"}, {5985, "Windows remote management"},
	{6443, "Kubernetes API"}, {8008, "HTTP alternate"}, {8081, "HTTP alternate"},
	{8086, "InfluxDB"}, {9000, "HTTP alternate"}, {9090, "Prometheus"},
	{9092, "Kafka"}, {9100, "Printer (raw)"}, {9200, "Elasticsearch"},
	{10000, "Webmin"}, {11211, "Memcached"}, {32400, "Plex"}, {49152, "Windows RPC (dynamic)"},
}

// Services returns the usual service name of each well-known port. A name is a
// convention, not proof of what is running on the port.
func Services() map[int]string {
	names := make(map[int]string, len(commonServices))
	for _, s := range commonServices {
		names[s.port] = s.name
	}
	return names
}

// Common returns the well-known ports, most common first.
func Common() []int {
	list := make([]int, len(commonServices))
	for i, s := range commonServices {
		list[i] = s.port
	}
	return list
}

FROM apache/kafka:3.9.0
ADD --checksum=sha256:ba74aad73934e59f4ca9c0779b49f1663c1fc7a81d5d99fc665bd5e5039310f5 --chmod=644 https://github.com/prometheus/jmx_exporter/releases/download/1.3.0/jmx_prometheus_javaagent-1.3.0.jar /opt/kafka/jmx-agent.jar
COPY deploy/compose/monitoring/kafka-jmx.yml /opt/kafka/jmx.yml
CMD ["/bin/bash", "-c", "export KAFKA_OPTS=-javaagent:/opt/kafka/jmx-agent.jar=9404:/opt/kafka/jmx.yml; exec /etc/kafka/docker/run"]

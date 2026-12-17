# Flink CDC + Flink SQL fixture image for e2e_12_flink_cdc.
#
# Flink 2.2.0 is the base image; Flink CDC 3.7.0-2.2 runs the YAML pipeline and
# openlineage-flink 1.56.0 is the job status listener that turns both jobs into
# OpenLineage events. The build context is this directory:
#
#   docker build -t metaxisdata-e2e-flink:3.7.0-2.2 test/e2e_etl/flink
#
# install.sh builds this image once and reuses it; FLINK_REBUILD=1 rebuilds.
FROM flink:2.2.0-scala_2.12-java17

ARG FLINK_CDC_VERSION=3.7.0-2.2
ARG OPENLINEAGE_VERSION=1.56.0
ARG JDBC_VERSION=4.1.0-2.2
ARG MYSQL_DRIVER_VERSION=9.1.0
ARG PG_DRIVER_VERSION=42.7.4
ARG MAVEN_REPO=https://repo1.maven.org/maven2
# archive.apache.org keeps every release; downloads.apache.org only keeps the
# current one and is much faster while a release is current.
ARG FLINK_CDC_URL=https://archive.apache.org/dist/flink/flink-cdc-3.7.0/flink-cdc-3.7.0-2.2-bin.tar.gz

USER root

# The Flink CDC CLI distribution and its pipeline connectors live under
# /opt/flink-cdc. The CDC runtime and the connectors are also exposed to the
# session cluster through /opt/flink/lib (see the copy step below); the tool
# submits the YAML pipeline with flink-cdc.sh --target remote.
RUN set -eux; \
    curl -fsSL "$FLINK_CDC_URL" -o /tmp/flink-cdc.tar.gz; \
    mkdir -p /opt/flink-cdc; \
    tar -xzf /tmp/flink-cdc.tar.gz -C /opt/flink-cdc --strip-components=1; \
    rm /tmp/flink-cdc.tar.gz; \
    curl -fsSL -o "/opt/flink-cdc/lib/flink-cdc-pipeline-connector-mysql-${FLINK_CDC_VERSION}.jar" \
      "$MAVEN_REPO/org/apache/flink/flink-cdc-pipeline-connector-mysql/${FLINK_CDC_VERSION}/flink-cdc-pipeline-connector-mysql-${FLINK_CDC_VERSION}.jar"; \
    curl -fsSL -o "/opt/flink-cdc/lib/flink-cdc-pipeline-connector-starrocks-${FLINK_CDC_VERSION}.jar" \
      "$MAVEN_REPO/org/apache/flink/flink-cdc-pipeline-connector-starrocks/${FLINK_CDC_VERSION}/flink-cdc-pipeline-connector-starrocks-${FLINK_CDC_VERSION}.jar"; \
    curl -fsSL -o "/opt/flink-cdc/lib/mysql-connector-j-${MYSQL_DRIVER_VERSION}.jar" \
      "$MAVEN_REPO/com/mysql/mysql-connector-j/${MYSQL_DRIVER_VERSION}/mysql-connector-j-${MYSQL_DRIVER_VERSION}.jar"; \
    curl -fsSL -o "/opt/flink/lib/openlineage-flink-${OPENLINEAGE_VERSION}.jar" \
      "$MAVEN_REPO/io/openlineage/openlineage-flink/${OPENLINEAGE_VERSION}/openlineage-flink-${OPENLINEAGE_VERSION}.jar"; \
    curl -fsSL -o "/opt/flink/lib/flink-sql-connector-mysql-cdc-${FLINK_CDC_VERSION}.jar" \
      "$MAVEN_REPO/org/apache/flink/flink-sql-connector-mysql-cdc/${FLINK_CDC_VERSION}/flink-sql-connector-mysql-cdc-${FLINK_CDC_VERSION}.jar"; \
    for m in core mysql postgres; do \
      curl -fsSL -o "/opt/flink/lib/flink-connector-jdbc-${m}-${JDBC_VERSION}.jar" \
        "$MAVEN_REPO/org/apache/flink/flink-connector-jdbc-${m}/${JDBC_VERSION}/flink-connector-jdbc-${m}-${JDBC_VERSION}.jar"; \
    done; \
    curl -fsSL -o "/opt/flink/lib/mysql-connector-j-${MYSQL_DRIVER_VERSION}.jar" \
      "$MAVEN_REPO/com/mysql/mysql-connector-j/${MYSQL_DRIVER_VERSION}/mysql-connector-j-${MYSQL_DRIVER_VERSION}.jar"; \
    curl -fsSL -o "/opt/flink/lib/postgresql-${PG_DRIVER_VERSION}.jar" \
      "$MAVEN_REPO/org/postgresql/postgresql/${PG_DRIVER_VERSION}/postgresql-${PG_DRIVER_VERSION}.jar"; \
    chown -R flink:flink /opt/flink-cdc

# A remote session cluster's JobManager and TaskManagers deserialize the job's
# operator factories from the cluster class path, not from jars passed with
# flink-cdc.sh --jar (those only reach the submitting CLI). Expose the CDC
# runtime and the pipeline connectors to the cluster by placing them in
# /opt/flink/lib; conf/config.yaml sets classloader.resolve-order=parent-first so
# the composer's user jars do not split one connector across two class loaders.
RUN cp /opt/flink-cdc/lib/flink-cdc-dist-*.jar /opt/flink-cdc/lib/flink-cdc-pipeline-connector-*.jar /opt/flink/lib/ \
    && chown flink:flink /opt/flink/lib/flink-cdc-*.jar

COPY conf/config.yaml /opt/flink/conf/config.yaml
COPY pipelines /opt/flink/e2e/pipelines
COPY sql /opt/flink/e2e/sql
RUN chown -R flink:flink /opt/flink/conf/config.yaml /opt/flink/e2e

USER flink

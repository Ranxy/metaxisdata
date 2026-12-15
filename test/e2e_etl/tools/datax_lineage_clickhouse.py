"""A DataX lineage plugin for ``clickhousereader`` and ``clickhousewriter``.

The DataX OpenLineage provider ships plugins for the MySQL-wire engines, PostgreSQL
and StarRocks; a reader or writer it has no plugin for is a dataset it cannot name,
and the hop then emits an event carrying no datasets at all - lineage that is not
wrong, just absent. The provider accepts extra plugins in its constructor, so this
fixture supplies its own rather than patching the provider, which lives in its own
repository.

The shapes it builds are the ones the server's resolver reads:

    namespace  ``clickhouse://127.0.0.1:8123``   the ClickHouse server, addressed by the
                                                port the JDBC URL names
    name       ``e2e_ods.dwd_customer_360``     database.table

ClickHouse has no schema below a database: a synced object lives at
``<instance>;<database>;;<table>`` and the resolver splits a two-part name that way,
so a three-part name (the shape a double-prefixed database would produce) would carry
a schema segment no ClickHouse object has. A ``table`` entry that already names its
database is therefore left alone instead of being prefixed again.

The namespace port is the HTTP port, 8123, because DataX's ClickHouse plugin speaks
only HTTP (``jdbc:clickhouse://127.0.0.1:8123/<db>``; the native port 9000 answers
"Port 9000 is for clickhouse-client program"). The instance is registered at its
native port 9000, and the server's resolver treats a ClickHouse server's native and
HTTP ports as the same endpoint (9000<->8123, 9440<->8443), so the dataset resolves to
the instance's GUID. No port translation happens here: the plugin emits the port the
job actually used.

``reader_names`` names ``clickhousereader`` too, although this fixture has no outbound
ClickHouse hop: this DataX build's clickhousereader jar is missing its LocalStrings
resource bundle and fails before reading a row, which is why the chain ends at
ClickHouse. Naming the reader keeps the plugin complete for a build that ships a
working reader.
"""

from __future__ import annotations

import logging
from urllib.parse import urlparse

from openlineage.client.event_v2 import Dataset
from openlineage.client.facet_v2 import schema_dataset

from airflow_provider_datax_openlineage.lineage.plugins.base import BaseDataXLineagePlugin

log = logging.getLogger(__name__)

DEFAULT_PORT = 8123


def parse_jdbc_url(jdbc_url: str) -> tuple[str, int, str]:
    """Extract host, port and database from a ClickHouse JDBC URL.

    Handles the spellings a DataX job can carry:

        jdbc:clickhouse://host:8123/database
        jdbc:clickhouse://host:8123/database?compress=0
        jdbc:clickhouse://host/database
        jdbc:clickhouse://host:8123
    """
    url = jdbc_url.removeprefix("jdbc:")
    parsed = urlparse(url)
    host = parsed.hostname or "localhost"
    port = parsed.port or DEFAULT_PORT
    database = parsed.path.lstrip("/").split("?")[0] if parsed.path else ""
    return host, port, database


def _build_schema_facet(columns: list[str]) -> schema_dataset.SchemaDatasetFacet | None:
    """Build a SchemaDatasetFacet from a DataX column list.

    Returns None if columns is empty or contains only '*' (select all).
    """
    if not columns or columns == ["*"]:
        return None
    fields = [schema_dataset.SchemaDatasetFacetFields(name=col) for col in columns]
    return schema_dataset.SchemaDatasetFacet(fields=fields)


class ClickhouseLineagePlugin(BaseDataXLineagePlugin):
    """Lineage plugin for clickhousereader / clickhousewriter."""

    def reader_names(self) -> list[str]:
        return ["clickhousereader"]

    def writer_names(self) -> list[str]:
        return ["clickhousewriter"]

    def parse_datasets(self, plugin_name: str, plugin_config: dict) -> list[Dataset]:
        datasets: list[Dataset] = []
        columns = plugin_config.get("column", [])
        schema_facet = _build_schema_facet(columns)
        facets = {"schema": schema_facet} if schema_facet else {}

        for conn in plugin_config.get("connection", []):
            # The readers use a list of jdbcUrls and the writer a single string;
            # both are normalised to a list here.
            jdbc_urls = conn.get("jdbcUrl", [])
            if isinstance(jdbc_urls, str):
                jdbc_urls = [jdbc_urls]
            tables = conn.get("table", [])
            if isinstance(tables, str):
                tables = [tables]
            selected_database = conn.get("selectedDatabase", "")

            for jdbc_url in jdbc_urls:
                host, port, database = parse_jdbc_url(jdbc_url)
                if not database:
                    database = selected_database

                namespace = f"clickhouse://{host}:{port}"
                for table in tables:
                    # A qualified table already names its database; prefixing it
                    # again would make a three-part name and resolve to a schema
                    # segment no ClickHouse object has.
                    if "." in table:
                        name = table
                    elif database:
                        name = f"{database}.{table}"
                    else:
                        name = table
                    datasets.append(Dataset(namespace=namespace, name=name, facets=facets))

        if not datasets:
            log.warning(
                "No ClickHouse datasets extracted from %s config; a jdbcUrl is required",
                plugin_name,
            )

        return datasets

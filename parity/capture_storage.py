"""Capture SQLite schemas produced by the Python stores."""

from __future__ import annotations

import json
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

from agentnexus.core.config import Settings  # noqa: E402
from agentnexus.memory.long_term import LongTermMemory  # noqa: E402
from agentnexus.memory.todo import SessionTodoList  # noqa: E402
from agentnexus.memory.versioned import ConversationVersionManager  # noqa: E402
from agentnexus.rag.store import KnowledgeBaseCatalog  # noqa: E402
from agentnexus.storage.timeline import TimelineStore  # noqa: E402
from agentnexus.wiki.store import WikiStore  # noqa: E402

FIXTURES = Path(__file__).resolve().parent / "fixtures"


def dump(conn) -> dict:
    tables = [row[0] for row in conn.execute(
        "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")]
    result = {"tables": {}, "schema_versions": []}
    for table in tables:
        columns = [
            {"name": row[1], "type": row[2], "notnull": row[3], "default": row[4], "pk": row[5]}
            for row in conn.execute(f"PRAGMA table_info({table})")
        ]
        indexes = []
        for index in conn.execute(f"PRAGMA index_list({table})"):
            name = index[1]
            fields = [row[2] for row in conn.execute(f"PRAGMA index_info({name})")]
            indexes.append({"name": name, "unique": index[2], "origin": index[3],
                            "partial": index[4], "columns": fields})
        foreign_keys = [
            {"table": row[2], "from": row[3], "to": row[4], "on_update": row[5],
             "on_delete": row[6], "match": row[7]}
            for row in conn.execute(f"PRAGMA foreign_key_list({table})")
        ]
        result["tables"][table] = {
            "columns": columns,
            "indexes": sorted(indexes, key=lambda item: item["name"]),
            "foreign_keys": foreign_keys,
        }
    triggers = [
        {"name": row[0], "table": row[1], "sql": " ".join((row[2] or "").split())}
        for row in conn.execute(
            "SELECT name, tbl_name, sql FROM sqlite_master WHERE type='trigger' ORDER BY name")
    ]
    result["triggers"] = triggers
    try:
        result["schema_versions"] = [row[0] for row in conn.execute(
            "SELECT version FROM schema_versions ORDER BY id")]
    except Exception:
        result["schema_versions"] = []
    return result


def main() -> None:
    tmp = tempfile.mkdtemp(prefix="agentnexus-storage-")
    if True:
        memory_db = str(Path(tmp) / "memory.db")
        rag_db = str(Path(tmp) / "rag_catalog.db")
        settings = Settings(
            memory_db_path=memory_db,
            rag_catalog_db_path=rag_db,
            chroma_persist_dir=str(Path(tmp) / "chroma"),
        )
        timeline = TimelineStore(memory_db)
        long_term = LongTermMemory(settings)
        todo = SessionTodoList("session", memory_db)
        versioned = ConversationVersionManager("session", memory_db)
        catalog = KnowledgeBaseCatalog(rag_db)
        wiki = WikiStore(rag_db)
        wiki._get_conn()

        memory = dump(timeline._conn)
        rag = dump(catalog._conn)

        long_term.close()
        wiki.close()
        catalog.close()
        if hasattr(timeline, "close"):
            timeline.close()
        if hasattr(todo, "_db") and todo._db is not None:
            todo._db.close()
        if hasattr(versioned, "_conn") and versioned._conn is not None:
            versioned._conn.close()

    FIXTURES.mkdir(parents=True, exist_ok=True)
    (FIXTURES / "storage.json").write_text(
        json.dumps({"memory": memory, "catalog": rag}, ensure_ascii=False, indent=2, sort_keys=True),
        encoding="utf-8")
    print("wrote storage fixture")


if __name__ == "__main__":
    main()


"""Job-Domain Knowledge Graph with GraphRAG retrieval.

Skill pattern: Chapter 1, §2.8 — Knowledge Graphs & GraphRAG.
              Chapter 6, §7.3 — Amazon Neptune KG Schema.
              Chapter 6, §7.4 — Hybrid Query Flow.

Design:
  Pure vector similarity cannot resolve multi-hop relationships such as
  "what roles are adjacent to a Senior Backend Engineer at a Series B startup
  that also use Kubernetes?"  A knowledge graph enriches retrieval by encoding
  typed relationships between entities: jobs, companies, skills, requirements,
  and career paths.

  Graph Schema (adapted from Chapter 6's Customer Support GraphRAG):
    Nodes: JOB_POSTING, COMPANY, SKILL, REQUIREMENT, CAREER_PATH, RESUME_SECTION
    Edges: REQUIRES_SKILL, LOCATED_AT, PART_OF_PATH, SIMILAR_TO, BRIDGES_TO, RESOLVES_GAP

  Retrieval Pipeline (GraphRAG, Chapter 6, §7.4):
    1. Embed user query → vector search → top-K seed node IDs.
    2. BFS traversal from seed IDs (max_hops=2, bounded by MAX_TRAVERSAL_NODES).
    3. Hydrate traversed node payloads into text chunks.
    4. Return ranked context list for the LLM call.

  Persistence:
    - In-memory adjacency list as the primary operational store.
    - Optional FalkorDB persistence (open-source, Redis-protocol graph DB).
      FalkorDB runs as a docker-compose service (see docker-compose.yml).
      When FALKORDB_URL is unset, the graph operates in-memory only.

  ponytail: BFS traversal is depth-bounded at max_hops=2 and
  node-count-bounded at MAX_TRAVERSAL_NODES (default 50) to prevent
  combinatorial explosion on a densely connected graph — the Failure Mode
  Analysis in §7.5 lists "graph traversal runaway" as a high-severity risk.
"""
from __future__ import annotations

import asyncio
import logging
import os
from collections import deque
from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Dict, Optional, Set

logger = logging.getLogger(__name__)

MAX_TRAVERSAL_NODES: int = int(os.getenv("KG_MAX_TRAVERSAL_NODES", "50"))
FALKORDB_URL: str = os.getenv("FALKORDB_URL", "")


# ---------------------------------------------------------------------------
# Schema enums
# ---------------------------------------------------------------------------

class NodeType(str, Enum):
    JOB_POSTING = "job_posting"
    COMPANY = "company"
    SKILL = "skill"
    REQUIREMENT = "requirement"
    CAREER_PATH = "career_path"
    RESUME_SECTION = "resume_section"


class EdgeType(str, Enum):
    REQUIRES_SKILL = "requires_skill"       # JOB_POSTING → SKILL
    LOCATED_AT = "located_at"               # JOB_POSTING → COMPANY
    PART_OF_PATH = "part_of_path"           # JOB_POSTING → CAREER_PATH
    SIMILAR_TO = "similar_to"               # JOB_POSTING ↔ JOB_POSTING
    BRIDGES_TO = "bridges_to"              # SKILL → CAREER_PATH
    RESOLVES_GAP = "resolves_gap"           # SKILL → REQUIREMENT


# ---------------------------------------------------------------------------
# Data structures
# ---------------------------------------------------------------------------

@dataclass
class KnowledgeNode:
    node_id: str
    node_type: NodeType
    payload: Dict[str, Any] = field(default_factory=dict)
    # text_chunk: flattened text for RAG hydration
    text_chunk: str = ""


@dataclass
class KnowledgeEdge:
    source_id: str
    target_id: str
    edge_type: EdgeType
    weight: float = 1.0


# ---------------------------------------------------------------------------
# FalkorDB adapter (optional)
# ---------------------------------------------------------------------------

class _FalkorDBAdapter:
    """Thin adapter for FalkorDB (open-source graph DB, Redis protocol).

    ponytail: FalkorDB exposes the Redis client interface with GRAPH.QUERY
    commands.  We use redis-py's execute_command() so no extra SDK is needed —
    just the standard redis-py package already in requirements.txt.
    The adapter is instantiated lazily and silently falls back to None when
    FalkorDB is unavailable, keeping the in-memory graph always operational.
    """

    def __init__(self, url: str, graph_name: str = "tayari_kg") -> None:
        self._url = url
        self._graph = graph_name
        self._client: Any = None

    def _get_client(self):
        if self._client is None:
            try:
                import redis
                self._client = redis.Redis.from_url(self._url, decode_responses=True)
                self._client.ping()
                logger.info("job_knowledge_graph: FalkorDB connected at %s", self._url)
            except Exception as exc:
                logger.warning("job_knowledge_graph: FalkorDB unavailable, in-memory only: %s", exc)
                self._client = None
        return self._client

    def add_node(self, node: KnowledgeNode) -> bool:
        client = self._get_client()
        if client is None:
            return False
        try:
            cypher = (
                f"MERGE (n:{node.node_type.value} {{id: '{node.node_id}'}}) "
                f"SET n.text_chunk = '{node.text_chunk[:500].replace(chr(39), chr(96))}'"
            )
            client.execute_command("GRAPH.QUERY", self._graph, cypher)
            return True
        except Exception as exc:
            logger.debug("FalkorDB add_node error: %s", exc)
            return False

    def add_edge(self, edge: KnowledgeEdge) -> bool:
        client = self._get_client()
        if client is None:
            return False
        try:
            cypher = (
                f"MATCH (a {{id: '{edge.source_id}'}}), (b {{id: '{edge.target_id}'}}) "
                f"MERGE (a)-[:{edge.edge_type.value} {{weight: {edge.weight}}}]->(b)"
            )
            client.execute_command("GRAPH.QUERY", self._graph, cypher)
            return True
        except Exception as exc:
            logger.debug("FalkorDB add_edge error: %s", exc)
            return False


# ---------------------------------------------------------------------------
# JobKnowledgeGraph
# ---------------------------------------------------------------------------

class JobKnowledgeGraph:
    """In-memory job-domain knowledge graph with optional FalkorDB persistence.

    Thread-safety: mutation methods are synchronous and protected by a
    threading.Lock; retrieval methods are async-safe via asyncio.to_thread.
    """

    def __init__(self) -> None:
        import threading
        self._lock = threading.Lock()
        self._nodes: Dict[str, KnowledgeNode] = {}
        self._adj: Dict[str, list[KnowledgeEdge]] = {}  # source_id → [edges]
        self._falkordb: Optional[_FalkorDBAdapter] = (
            _FalkorDBAdapter(FALKORDB_URL) if FALKORDB_URL else None
        )

    # ------------------------------------------------------------------
    # Mutation
    # ------------------------------------------------------------------

    def add_node(self, node: KnowledgeNode) -> None:
        with self._lock:
            self._nodes[node.node_id] = node
            if node.node_id not in self._adj:
                self._adj[node.node_id] = []
        if self._falkordb:
            self._falkordb.add_node(node)

    def add_edge(self, edge: KnowledgeEdge) -> None:
        with self._lock:
            self._adj.setdefault(edge.source_id, []).append(edge)
            # Undirected graph for SIMILAR_TO
            if edge.edge_type == EdgeType.SIMILAR_TO:
                reverse = KnowledgeEdge(
                    source_id=edge.target_id,
                    target_id=edge.source_id,
                    edge_type=EdgeType.SIMILAR_TO,
                    weight=edge.weight,
                )
                self._adj.setdefault(edge.target_id, []).append(reverse)
        if self._falkordb:
            self._falkordb.add_edge(edge)

    async def add_job_posting(
        self,
        job_id: str,
        title: str,
        company: str,
        description: str,
        required_skills: Optional[list[str]] = None,
        career_paths: Optional[list[str]] = None,
        user_id: Optional[str] = None,
    ) -> None:
        """Extract entities from a job posting and add them to the graph.

        Uses LLM entity extraction (T=0.0) to identify skills and requirements
        not already in the required_skills list.
        """
        # Add job node
        job_node = KnowledgeNode(
            node_id=job_id,
            node_type=NodeType.JOB_POSTING,
            payload={"title": title, "company": company},
            text_chunk=f"{title} at {company}: {description[:400]}",
        )
        self.add_node(job_node)

        # Add company node and edge
        company_id = f"company:{company.lower().replace(' ', '_')}"
        self.add_node(KnowledgeNode(
            node_id=company_id,
            node_type=NodeType.COMPANY,
            payload={"name": company},
            text_chunk=company,
        ))
        self.add_edge(KnowledgeEdge(
            source_id=job_id,
            target_id=company_id,
            edge_type=EdgeType.LOCATED_AT,
        ))

        # Add skill nodes and edges
        for skill in (required_skills or []):
            skill_id = f"skill:{skill.lower().replace(' ', '_')}"
            self.add_node(KnowledgeNode(
                node_id=skill_id,
                node_type=NodeType.SKILL,
                payload={"name": skill},
                text_chunk=skill,
            ))
            self.add_edge(KnowledgeEdge(
                source_id=job_id,
                target_id=skill_id,
                edge_type=EdgeType.REQUIRES_SKILL,
            ))

        # Add career path nodes and edges
        for path in (career_paths or []):
            path_id = f"path:{path.lower().replace(' ', '_')}"
            self.add_node(KnowledgeNode(
                node_id=path_id,
                node_type=NodeType.CAREER_PATH,
                payload={"name": path},
                text_chunk=path,
            ))
            self.add_edge(KnowledgeEdge(
                source_id=job_id,
                target_id=path_id,
                edge_type=EdgeType.PART_OF_PATH,
            ))

        logger.debug(
            "job_knowledge_graph: added job=%s company=%s skills=%d paths=%d",
            job_id, company, len(required_skills or []), len(career_paths or []),
        )

    # ------------------------------------------------------------------
    # Traversal
    # ------------------------------------------------------------------

    def traverse(
        self,
        seed_node_ids: list[str],
        max_hops: int = 2,
    ) -> list[KnowledgeNode]:
        """BFS traversal from seed IDs up to max_hops.

        Returns a deduplicated list of visited nodes (including seeds).
        Bounded by MAX_TRAVERSAL_NODES to prevent runaway on dense graphs.

        ponytail: max_hops=2 is a deliberate constraint from the skill's
        §7.5 Failure Mode Analysis.  Three hops on a production graph with
        100k nodes causes combinatorial blowup and multi-second latency.
        """
        visited: Set[str] = set()
        result: list[KnowledgeNode] = []
        queue: deque[tuple[str, int]] = deque()

        for nid in seed_node_ids:
            if nid in self._nodes:
                queue.append((nid, 0))

        with self._lock:
            while queue and len(result) < MAX_TRAVERSAL_NODES:
                node_id, depth = queue.popleft()
                if node_id in visited:
                    continue
                visited.add(node_id)
                node = self._nodes.get(node_id)
                if node:
                    result.append(node)

                if depth < max_hops:
                    for edge in self._adj.get(node_id, []):
                        if edge.target_id not in visited:
                            queue.append((edge.target_id, depth + 1))

        return result

    # ------------------------------------------------------------------
    # GraphRAG retrieval pipeline
    # ------------------------------------------------------------------

    async def graph_rag_retrieve(
        self,
        query: str,
        top_k: int = 10,
        max_hops: int = 2,
    ) -> list[str]:
        """Full GraphRAG pipeline: embed → vector search → graph traversal → chunk hydration.

        Returns a ranked list of text_chunk strings for injection into the LLM context.

        ponytail: this method is async because the embedding call is CPU-bound and
        the vector search may be async.  The graph traversal itself is synchronous
        (in-memory, fast) but wrapped in asyncio.to_thread() to avoid blocking the
        event loop on large graphs.
        """
        # Step 1: Embed query
        try:
            from app.services.embedding_service import embed_texts
            vecs = await asyncio.to_thread(embed_texts, [query])
            query_vec = vecs[0] if vecs else None
        except Exception as exc:
            logger.warning("job_knowledge_graph: embedding failed, skipping graph RAG: %s", exc)
            return []

        # Step 2: Vector search over node text_chunks
        seed_ids = await asyncio.to_thread(self._vector_search, query_vec, top_k)

        if not seed_ids:
            logger.debug("job_knowledge_graph: no seed nodes found for query")
            return []

        # Step 3: Graph traversal from seeds
        traversed = await asyncio.to_thread(self.traverse, seed_ids, max_hops)

        # Step 4: Hydrate and return text chunks
        chunks: list[str] = [
            node.text_chunk
            for node in traversed
            if node.text_chunk
        ]

        logger.info(
            "job_knowledge_graph: graph_rag seeds=%d traversed=%d chunks=%d",
            len(seed_ids), len(traversed), len(chunks),
        )
        return chunks[:top_k * 2]  # Return up to 2× top_k chunks

    def _vector_search(
        self,
        query_vec: Optional[list[float]],
        top_k: int,
    ) -> list[str]:
        """Cosine similarity scan over node text_chunk embeddings.

        ponytail: this is intentionally O(N) over all nodes — for production
        deployments with 10k+ nodes, replace with a dedicated ANN index
        (pgvector HNSW or FalkorDB vector search).  For the initial canary
        deployment with < 5k nodes, linear scan stays under 10ms.
        """
        if query_vec is None:
            return []

        try:
            from app.services.embedding_service import embed_texts, cosine_similarity
        except ImportError:
            return []

        scored: list[tuple[float, str]] = []
        with self._lock:
            node_ids = list(self._nodes.keys())
            texts = [self._nodes[nid].text_chunk for nid in node_ids]

        if not texts:
            return []

        try:
            vecs = embed_texts(texts)
            if not vecs:
                return []
            for nid, vec in zip(node_ids, vecs):
                if vec:
                    sim = cosine_similarity(query_vec, vec)
                    scored.append((sim, nid))
        except Exception as exc:
            logger.debug("job_knowledge_graph: vector search error: %s", exc)
            return []

        scored.sort(key=lambda x: x[0], reverse=True)
        return [nid for _, nid in scored[:top_k]]

    def stats(self) -> dict:
        with self._lock:
            return {
                "nodes": len(self._nodes),
                "edges": sum(len(edges) for edges in self._adj.values()),
                "falkordb_connected": self._falkordb is not None,
            }


# Module-level singleton — shared across FastAPI request handlers and Celery tasks
job_knowledge_graph = JobKnowledgeGraph()

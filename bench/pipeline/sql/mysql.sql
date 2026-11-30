-- MySQL source for target B. Load the deterministic CSV with
-- setup-db.sh after this schema is applied.
DROP TABLE IF EXISTS bench_source_off;
DROP TABLE IF EXISTS bench_source;
CREATE TABLE bench_source (
  id         BIGINT        NOT NULL PRIMARY KEY,
  name       VARCHAR(64)   NOT NULL,
  email      VARCHAR(96)   NOT NULL,
  age        INT           NOT NULL,
  score      DECIMAL(10,2) NOT NULL,
  status     VARCHAR(16)   NOT NULL,
  city       VARCHAR(32)   NOT NULL,
  payload    VARCHAR(255)  NOT NULL,
  created_at DATETIME(3)   NOT NULL,
  updated_at DATETIME(3)   NOT NULL,
  flag       TINYINT       NOT NULL,
  note       VARCHAR(128)  NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

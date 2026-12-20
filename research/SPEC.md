# SPEC — B-tree trong Database: storage engine, các cấu trúc chỉ mục và bộ benchmark

| Mục | Giá trị |
|---|---|
| Phiên bản spec | 0.1 (bản nháp để nhóm thống nhất) |
| Ngày | 2026-12-05 |
| Ngôn ngữ cài đặt | Go (một phiên bản cố định, khai báo trong `go.mod`) |
| Nguồn | Tài liệu kế hoạch “Phương pháp thực hiện – Bài tập lớn DSA”, bộ slide trình bày với thầy, mockup giao diện benchmark |
| Mô hình phát triển | Spec-Driven Development + Test-Driven Development |

---

## 0. Cách dùng spec này

### 0.1 Quy ước ID

| Tiền tố | Ý nghĩa | Ví dụ |
|---|---|---|
| `REQ-<MODULE>-NN` | Yêu cầu chức năng, có tiêu chí chấp nhận | `REQ-BP-03` |
| `NFR-NN` | Yêu cầu phi chức năng | `NFR-02` |
| `T-<MODULE>-NN` | Test cụ thể kiểm chứng một hoặc nhiều REQ | `T-BP-03` |
| `DEC-NN` | Quyết định thiết kế đã chốt | `DEC-04` |
| `OQ-NN` | Câu hỏi mở, cần chốt trước khi code phần liên quan | `OQ-02` |
| `RQ1`–`RQ6` | Câu hỏi nghiên cứu (mục 2) | |

Module: `PAGER`, `PAGE`, `BP` (buffer pool), `IDX` (interface chung), `BT` (B-tree), `BPT` (B+tree), `HASH`, `LSM`, `CHK` (invariant checker), `TH` (test harness), `CFG` (cấu hình), `WL` (workload), `BENCH` (benchmark runner), `ENV` (môi trường), `ANA` (phân tích), `UI` (giao diện, phần mở rộng).

### 0.2 Quy trình Spec-Driven + TDD cho mỗi REQ

1. **Đọc REQ** và tiêu chí chấp nhận (Given / When / Then). Nếu mơ hồ: mở `OQ`, không đoán.
2. **Viết test trước** theo các `T-` được liệt kê cho REQ đó. Chạy để thấy **đỏ**.
3. **Cài đặt tối thiểu** cho test **xanh**.
4. **Refactor**, chạy lại toàn bộ test, `go vet`, invariant checker.
5. **Pull request** ghi rõ REQ và T đã xử lý; cần một người review; CI phải xanh.
6. Thay đổi hành vi thì **sửa spec trước**, rồi mới sửa test và code.

### 0.3 Định nghĩa “xong” (Definition of Done)

Một REQ được coi là xong khi:

- Mọi `T-` liên kết với REQ đều xanh trên CI.
- Với cấu trúc dữ liệu: differential test với `map` 1 triệu thao tác không lệch; fuzz 60 giây trên CI và 1 giờ trước khi đóng băng không lỗi; invariant checker không báo lỗi sau mỗi thao tác trong chế độ debug.
- Không giảm độ phủ test của package (mục tiêu ≥ 85% dòng lệnh cho `storage/`, `btree/`, `bplustree/`, `exthash/`, `lsm/`).
- Có mô tả ngắn trong README của package.

---

## 1. Bối cảnh và phạm vi

### 1.1 Bối cảnh

B-tree và B+tree là cấu trúc chỉ mục mặc định của hầu hết database quan hệ, nhưng không thắng mọi workload: LSM-tree mạnh khi ghi nhiều, hash index mạnh khi tra cứu bằng (=). Đề tài lấy **B-tree cổ điển làm mốc**, cài đặt từ đầu một index lưu trên đĩa, so sánh các phương án cài đặt của chính B-tree, rồi so **bản cài đặt tốt nhất của B-tree với bản tốt nhất** của B+tree, extendible hash và LSM-tree trên cùng một nền lưu trữ.

### 1.2 Trong phạm vi

- Nền lưu trữ chung: pager, slotted page codec, buffer pool.
- Bốn cấu trúc chỉ mục key-value trên đĩa: B-tree, B+tree, extendible hash, LSM-tree; mỗi cấu trúc có bộ `Options` để bật các phương án cài đặt.
- Invariant checker, differential test, fuzz.
- Benchmark harness: sinh workload, chạy theo file cấu hình, đo metric, xuất CSV và chuỗi thời gian.
- Runner chạy ma trận thí nghiệm, kiểm tra môi trường, thử nghiệm A/A.
- Pipeline phân tích: median, khoảng tin cậy, tỉ lệ so với B-tree tốt nhất, biểu đồ.

### 1.3 Ngoài phạm vi

- Tầng SQL, parser, optimizer, catalog.
- Nhiều writer đồng thời, lock manager, MVCC.
- Crash recovery đầy đủ (không có ARIES; LSM có WAL chỉ ghi, xem `DEC-06`).
- Key/value độ dài thay đổi trong một lần chạy (`DEC-02`).
- Benchmark cấp hệ thống (TPC-C, nhiều client).

### 1.4 Phần mở rộng (chỉ làm khi phần lõi xong)

- Bε-tree.
- Giao diện benchmark (mục 11).
- Endpoint `/metrics` cho Prometheus và dashboard Grafana để demo.
- Baseline SQLite / LMDB / RocksDB.

---

## 2. Câu hỏi nghiên cứu và truy vết

| RQ | Câu hỏi | Metric chính | REQ chính |
|---|---|---|---|
| RQ1 | Hành vi thực tế của B-tree có khớp lý thuyết không (chiều cao, I/O mỗi thao tác, fill factor, số split)? | height, page_reads/op, fill_factor, splits | REQ-BT-*, REQ-BENCH-05, REQ-INSP-02, REQ-INSP-03 |
| RQ2 | Các phương án cài đặt của cùng một B-tree làm hiệu quả thay đổi bao nhiêu, phương án nào hợp tình huống nào? | page I/O/op, fill, splits, p99 | REQ-BT-10..16 |
| RQ3 | B+tree cải thiện gì so với B-tree, B-tree còn giữ lợi thế nào? | height, page_reads/op, scan cost | REQ-BPT-* |
| RQ4 | Khi tra cứu bằng (=), hash index hơn B-tree bao nhiêu, B-tree giữ được gì? | page_reads/op, hit rate, p99 | REQ-HASH-* |
| RQ5 | Khi ghi nhiều, LSM-tree hơn B-tree bao nhiêu và phải trả giá gì? | write/read/space amplification, throughput, p99 | REQ-LSM-* |
| RQ6 | B-tree nằm ở đâu trên tam giác RUM so với các cấu trúc thay thế; khi nào dùng hay thay B-tree? | read/write/space amplification | REQ-ANA-* |

---

## 3. Quyết định thiết kế đã chốt

| ID | Quyết định | Lý do |
|---|---|---|
| DEC-01 | Ngôn ngữ Go; một bản build `bin/bench` chứa mọi cấu trúc và mọi phương án | Năng suất cao; benchmark chỉ đổi cấu hình, không đổi code |
| DEC-02 | Key và value **cố định kích thước trong mỗi lần chạy** (key mặc định 16 B; value 16 / 100 / 500 B) | Số khóa mỗi node đúng định nghĩa bậc t; chiều cao đo được so thẳng với lý thuyết |
| DEC-03 | So sánh khóa bằng `bytes.Compare`; khóa số nguyên mã hóa big-endian | Thứ tự byte trùng thứ tự số |
| DEC-04 | Mỗi index dùng **một file riêng**; page 0 là meta page | Đo kích thước file và I/O tách bạch |
| DEC-05 | Một writer, một luồng; không có lock | Ngoài phạm vi concurrency |
| DEC-06 | Chính sách bền chung: dữ liệu chỉ được coi là bền sau `Flush()` (gọi mỗi `batch_ops` thao tác). B-tree, B+tree, hash: ghi dirty page rồi `fsync`. LSM: append thay đổi vào WAL rồi `fsync` WAL; WAL không cần phát lại | Cùng mức độ bền cho mọi cấu trúc; chi phí WAL của LSM được tính vào write amplification |
| DEC-07 | Không có crash recovery; mở lại file sau `Close()` sạch phải đọc được dữ liệu | Giữ phạm vi |
| DEC-08 | Hàm băm của extendible hash: FNV-1a 64 bit (`hash/fnv`) | Tất định giữa các lần chạy |
| DEC-09 | LSM compaction **đồng bộ** (chạy trong thao tác ghi kích hoạt nó), tối đa 2 level | Đơn giản; tác động lên p99 được đo và báo cáo |
| DEC-10 | Bằng chứng chính là số page I/O; throughput và latency là bằng chứng phụ | Không phụ thuộc máy, không bị GC làm nhiễu |
| DEC-11 | So sánh theo nguyên tắc **tốt nhất với tốt nhất**, cùng công sức tinh chỉnh, tiêu chí chọn đặt trước; thêm so sánh phụ **mặc định với mặc định** | Công bằng |
| DEC-12 | Benchmark chính thức chạy trên Linux thật, SSD; giao diện chạy trên máy khác | Tránh nhiễu |

---

## 4. Kiến trúc

### 4.1 Phân lớp

```
┌──────────────────────────────────────────────────────────────┐
│ cmd/bench (benchmark harness)   tests/ (differential, fuzz)  │
└───────────────┬──────────────────────────────────────────────┘
                │ chỉ gọi interface Index
┌───────────────▼──────────────────────────────────────────────┐
│ index.Index: Get · Put · Delete · Scan · Flush · Stats · Check│
├──────────┬──────────┬────────────────┬───────────────────────┤
│ btree    │ bplustree│ exthash        │ lsm (memtable trong RAM)│
├──────────┴──────────┴────────────────┴───────────────────────┤
│ storage/bufferpool: Clock, pin/unpin, dirty, hit/miss          │
├────────────────────────────────────────────────────────────────┤
│ storage/pager: page cố định, cấp phát, free list, đếm I/O, fsync│
├────────────────────────────────────────────────────────────────┤
│ File trên SSD (ext4/xfs)                                        │
└────────────────────────────────────────────────────────────────┘
```

Quy tắc phụ thuộc: package ở trên chỉ import package ở dưới. `btree`, `bplustree`, `exthash`, `lsm` không import lẫn nhau. Harness không import trực tiếp package cấu trúc, chỉ dùng `index.Open(cfg)` (`REQ-IDX-05`).

### 4.2 Bố cục repo

```
btree-study/
├── go.mod
├── storage/
│   ├── pager/        pager.go, freelist.go, stats.go
│   ├── page/         layout.go, slotted.go, meta.go
│   └── bufferpool/   pool.go, clock.go, stats.go
├── index/            index.go (interface, Stats, lỗi), registry.go (Open theo config)
├── btree/            tree.go, search.go, insert.go, delete.go, scan.go, bulkload.go, options.go
├── bplustree/        (cấu trúc tương tự btree/)
├── exthash/          dir.go, bucket.go, options.go
├── lsm/              memtable.go (skiplist), wal.go, sstable.go, bloom.go, compaction.go, options.go
├── check/            btree.go, bplustree.go, exthash.go, lsm.go, pool.go
├── inspect/          scan.go (quét file), levels.go, fill.go, dump.go, trace.go, preflight.go
├── internal/testutil/ model.go (map + sorted keys), ops.go (sinh chuỗi thao tác)
├── tests/            differential_test.go, fuzz_test.go, reopen_test.go
├── bench/
│   ├── config/       schema.go, validate.go, expand.go (sinh ma trận)
│   ├── workload/     keygen.go, zipf.go, ycsb.go
│   ├── metrics/      counters.go, histogram.go, timeseries.go
│   └── runner/       run.go (một lần chạy)
├── cmd/
│   ├── bench/        main.go: chạy một file cấu hình
│   ├── runall/       main.go: hàng đợi, preflight, A/A
│   ├── inspect/      main.go: đọc file sau pha nạp, xuất results/structure/<run_id>.json
│   └── repl/         main.go: thao tác tay, in cây (demo)
├── analysis/         analyze.py, plots.py, select_best.py (Python + pandas)
├── ui/               (mở rộng) app.py (Streamlit)
├── runs/             file cấu hình sinh ra
└── results/          runs.csv, timeseries/, structure/, logs/, env.json, best_configs.json
```

---

## 5. Yêu cầu chức năng

### 5.0 Kiến thức nền B-tree và hình dung tầng storage

Mục này là **tài liệu tham chiếu** để đọc các mục 5.1–5.6, không thêm yêu cầu mới. Phần A nhắc lại lý thuyết B-tree và B+tree theo cách gắn với ổ đĩa và với code. Phần B là các hình minh họa vật lý. Số liệu ví dụ dùng cấu hình chuẩn: page 4096 B, key 16 B, value 100 B. Mã giả viết theo quy ước của môn học (kiểu Pascal: `:=`, `for…to…do`, `begin/end`, `NIL`, `record`), chỉ số mảng bắt đầu từ 1 như giáo trình; code Go thật dùng chỉ số từ 0.

#### A1. Vì sao B-tree hợp với ổ đĩa

- Ổ đĩa (kể cả SSD) đọc ghi theo **khối** (4 KB). Đọc 1 byte hay 4096 byte đều tốn một lần truy cập. So với một phép so sánh trong RAM, một lần đọc ngẫu nhiên từ đĩa chậm hơn hàng nghìn đến hàng triệu lần.
- Vì vậy chi phí của cấu trúc trên đĩa được đo bằng **số khối phải đọc/ghi** (mô hình DAM của Aggarwal và Vitter, 1988), không phải số phép so sánh.
- Cây nhị phân cân bằng (AVL, đỏ-đen) với N = 10 triệu khóa cao khoảng log₂ 10⁷ ≈ 23,3, tức khoảng **24 lần đọc ngẫu nhiên** cho một lần tìm nếu mỗi node nằm ở một khối khác nhau.
- B-tree gom **nhiều khóa vào một node và cho mỗi node đúng bằng một page**. Mỗi node có hàng chục đến hàng trăm con, nên cây rất thấp: với cấu hình chuẩn chỉ **5–6 mức**, tức 5–6 lần đọc.
- Tổng quát: số lần đọc ≈ log_B N thay cho log₂ N, nhỏ hơn log₂ B lần (với B = 32: nhỏ hơn 5 lần).

#### A2. Định nghĩa B-tree bậc tối thiểu t (theo Cormen và cộng sự, chương B-tree)

Một B-tree với **bậc tối thiểu t ≥ 2** thỏa 5 tính chất:

1. Mỗi node x lưu `x.n` khóa, sắp tăng dần: `x.key[1] < x.key[2] < … < x.key[x.n]`.
2. Node lá có cờ `leaf = true`. Node trong có `x.n + 1` con `x.c[1..x.n+1]`.
3. Khóa phân tách khoảng: mọi khóa k trong cây con `x.c[i]` thỏa `x.key[i−1] < k < x.key[i]`.
4. **Mọi lá cùng độ sâu.**
5. Mọi node trừ gốc có **ít nhất t − 1 khóa** (ít nhất t con); mọi node có **nhiều nhất 2t − 1 khóa** (nhiều nhất 2t con). Node có đúng 2t − 1 khóa gọi là **đầy**. Gốc (nếu cây khác rỗng) có ít nhất 1 khóa.

Ví dụ t = 2: mỗi node có 1–3 khóa, 2–4 con (còn gọi là cây 2-3-4).

Khai báo node theo quy ước môn học, và nó nằm ở đâu trong page (mục 5.2):

```pascal
type
  PageID = integer;                 { "con trỏ" trên đĩa là số hiệu page, không phải địa chỉ RAM }
  Node = record
    n    : integer;                 { số khóa            → header.cell_count       }
    leaf : boolean;                 { là lá?             → header.flags bit 0       }
    key  : array[1..2t-1] of Key;   { khóa thứ i         → cell i: 16 B key         }
    value: array[1..2t-1] of Value; { value thứ i        → cell i: 100 B value      }
    c    : array[1..2t] of PageID;  { con c[1..n]        → cell i: 8 B child        }
                                    { con c[n+1]         → header.aux1              }
  end;
{ T.root → meta page (page 0).root_page }
```

#### A3. Chiều cao: công thức, chứng minh và con số cụ thể

**Quy ước trong spec này:** “chiều cao” và `Stats.Height` là **số mức L** (gốc là mức 1, lá là mức L). Sách dùng h = số cạnh từ gốc đến lá, nên **L = h + 1**. Một lookup lúc cache lạnh đọc **tối đa L page**.

**Cận trên (cây gầy nhất).** Đếm số khóa ít nhất mà một cây cao h phải có:
- Gốc có ít nhất 1 khóa, nên mức sâu 1 có ít nhất 2 node.
- Mỗi node không phải gốc có ít nhất t con, nên mức sâu i có ít nhất 2t^(i−1) node, mỗi node ít nhất t − 1 khóa.
- Vậy n ≥ 1 + (t − 1) · Σ_{i=1..h} 2t^(i−1) = 1 + 2(t − 1)·(t^h − 1)/(t − 1) = **2t^h − 1**.
- Suy ra **h ≤ log_t((n + 1)/2)**, tức **L ≤ ⌊log_t((n + 1)/2)⌋ + 1**.

**Cận dưới (cây béo nhất).** Mỗi node tối đa 2t − 1 khóa và 2t con, nên L mức chứa tối đa (2t)^L − 1 khóa. Suy ra **L ≥ ⌈log_{2t}(n + 1)⌉**.

**Con số với cấu hình chuẩn** (t = 16, tức 31 khóa và 32 con mỗi node, n = 10⁷):
- Cận dưới: ⌈log₃₂(10⁷ + 1)⌉ = ⌈4,65⌉ = **5 mức**.
- Cận trên: ⌊log₁₆(5·10⁶)⌋ + 1 = ⌊5,56⌋ + 1 = **6 mức**.
- Vậy B-tree với 10 triệu bản ghi luôn có **5 hoặc 6 mức**; con số cụ thể phụ thuộc độ đầy của node (mục A9).

#### A4. Từ cây logic đến file trên đĩa

- **Node = page.** Mỗi node chiếm trọn một page 4096 B. Page là đơn vị đọc ghi duy nhất giữa đĩa và bộ nhớ.
- **Con trỏ = số hiệu page.** Trên đĩa không có địa chỉ RAM. Con c[i] lưu một `PageID`; vị trí byte trong file là `offset = PageID × 4096` (Hình 2).
- **Gốc nằm ở đâu?** Số hiệu page gốc lưu trong meta page (page 0). Mọi thao tác bắt đầu bằng việc đọc `root_page` từ meta (meta thường luôn nằm sẵn trong buffer pool).
- **Sức chứa một node** (mục 5.5): `K = ⌊(P − H) / (k + v + 8 + 2)⌋ = ⌊4056 / 126⌋ = 32`, rồi `t = ⌊(K + 1)/2⌋ = 16`, dùng tối đa `2t − 1 = 31` khóa. Mỗi khóa tốn 126 B: key 16 + value 100 + con trái 8 + slot 2.
- **Vì sao dùng slotted page** (Hình 3): chèn khóa vào giữa node chỉ cần dời mảng slot 2 B mỗi mục, không phải dời các cell 124 B. Tìm kiếm nhị phân chạy trên mảng slot.
- **Vì sao khóa mã hóa big-endian:** để so sánh byte (`bytes.Compare`) cho cùng thứ tự với so sánh số. Ví dụ với little-endian, 256 = `00 01 …` lại nhỏ hơn 1 = `01 00 …` khi so từng byte, sai thứ tự.
- **Sửa dữ liệu không ghi đĩa ngay.** Code sửa byte trong frame của buffer pool rồi đánh dấu dirty. Page chỉ xuống đĩa khi frame bị đẩy ra hoặc khi `Flush()` (Hình 1, Hình 4). Nhờ vậy nhiều thay đổi trên cùng một page chỉ tốn một lần ghi.

#### A5. Tìm kiếm (Search)

```pascal
function BTreeSearch(x: PageID; k: Key; var hit: PageID; var pos: integer): boolean;
var X: Node; i: integer;
begin
  X := DiskRead(x);                          { = pool.Fetch(x); miss thì pread }
  i := 1;
  while (i <= X.n) and (k > X.key[i]) do     { code dùng tìm nhị phân trên slot }
    i := i + 1;
  if (i <= X.n) and (k = X.key[i]) then
  begin hit := x; pos := i; BTreeSearch := true end      { B-tree dừng sớm ở node trong }
  else if X.leaf then BTreeSearch := false
  else BTreeSearch := BTreeSearch(X.c[i], k, hit, pos)   { xuống con thứ i }
end;
```

- **Trên đĩa:** mỗi mức một lần `Fetch`, tối đa L page. Lúc cache lạnh mỗi `Fetch` là một `pread` ngẫu nhiên. Lúc cache nóng, các mức trên gần như luôn hit, chỉ lá còn miss.
- **CPU:** tìm trong node O(log t) với tìm nhị phân, O(t) với tìm tuyến tính. Tổng O(log n).
- **Trong code Go:** vòng lặp thay đệ quy: `f := pool.Fetch(id)` → `i, found := page.Search(f.Data, key)` → nếu chưa thấy thì lấy `child := page.ChildAt(f.Data, i)` → `pool.Unpin(f, false)` → `id = child`.

#### A6. Chèn (Insert) và tách node (split)

**Ý tưởng:** luôn chèn vào lá. Node vượt quá 2t − 1 khóa thì **tách quanh khóa giữa**: nửa trái giữ t − 1 khóa, khóa giữa **đi lên** cha, nửa phải t − 1 khóa sang một page mới. Cha có thể đầy theo và tách tiếp. **Chiều cao chỉ tăng khi gốc bị tách**, nên mọi lá luôn cùng độ sâu.

Thủ tục tách của giáo trình (con thứ i của x đang đầy, x chưa đầy):

```pascal
procedure SplitChild(x: PageID; i: integer);
var X, Y, Z: Node; z: PageID; j: integer;
begin
  X := DiskRead(x);
  Y := DiskRead(X.c[i]);                     { y đang đầy: 2t-1 khóa }
  z := AllocateNode;                         { pool.NewPage → pager.Alloc: free list hoặc nối cuối file }
  Z.leaf := Y.leaf;  Z.n := t - 1;
  for j := 1 to t - 1 do                     { nửa phải của y sang z }
  begin Z.key[j] := Y.key[j + t]; Z.value[j] := Y.value[j + t] end;
  if not Y.leaf then
    for j := 1 to t do Z.c[j] := Y.c[j + t];
  Y.n := t - 1;                              { y giữ nửa trái }
  for j := X.n + 1 downto i + 1 do X.c[j + 1] := X.c[j];
  X.c[i + 1] := z;
  for j := X.n downto i do
  begin X.key[j + 1] := X.key[j]; X.value[j + 1] := X.value[j] end;
  X.key[i] := Y.key[t]; X.value[i] := Y.value[t];   { khóa giữa đi lên x }
  X.n := X.n + 1;
  DiskWrite(Y); DiskWrite(Z); DiskWrite(X)   { 3 page bẩn: Unpin(…, dirty = true) }
end;

procedure Insert(k: Key; v: Value);          { phương án "split chủ động khi đi xuống" }
var r, s: PageID; R: Node;
begin
  r := Meta.root;  R := DiskRead(r);
  if R.n = 2*t - 1 then                      { gốc đầy: tạo gốc mới, cây cao thêm 1 }
  begin
    s := AllocateNode;                       { S.leaf := false; S.n := 0; S.c[1] := r }
    Meta.root := s;
    SplitChild(s, 1);
    InsertNonFull(s, k, v)
  end
  else InsertNonFull(r, k, v)
end;

procedure InsertNonFull(x: PageID; k: Key; v: Value);
var X, C: Node; i: integer;
begin
  X := DiskRead(x);  i := X.n;
  if X.leaf then
  begin                                      { dời các khóa lớn hơn sang phải rồi chèn }
    while (i >= 1) and (k < X.key[i]) do
    begin X.key[i + 1] := X.key[i]; X.value[i + 1] := X.value[i]; i := i - 1 end;
    X.key[i + 1] := k;  X.value[i + 1] := v;  X.n := X.n + 1;
    DiskWrite(X)
  end
  else
  begin
    while (i >= 1) and (k < X.key[i]) do i := i - 1;
    i := i + 1;
    C := DiskRead(X.c[i]);
    if C.n = 2*t - 1 then
    begin
      SplitChild(x, i);
      if k > X.key[i] then i := i + 1        { khóa mới thuộc nửa phải }
    end;
    InsertNonFull(X.c[i], k, v)
  end
end;
```

(Mã giả bỏ qua trường hợp khóa đã tồn tại; spec quy định ghi đè value tại chỗ, `REQ-BT-02`.)

**Phương án mặc định là thủ tục chủ động ở trên, đúng như bài giảng (Lecture 6, CLRS chương 18). Phương án thay thế “split khi tràn” (`REQ-BT-10`):**
1. Đi từ gốc xuống lá, ghi lại đường đi (stack các `PageID` và vị trí con).
2. Chèn vào lá. Nếu lá có 2t − 1 khóa trở xuống thì xong.
3. Nếu lá tràn (2t khóa), tách thành hai node, đẩy khóa giữa lên cha lấy từ stack.
4. Lặp bước 3 với cha nếu cha tràn. Nếu gốc tràn thì tạo gốc mới, cây cao thêm 1.

Khác biệt: phương án mặc định chỉ tách khi thật sự cần; phương án chủ động tách sẵn mọi node đầy trên đường đi, có thể tách cả những node không cần tách, đổi lại chỉ đi một lượt từ trên xuống.

**Ví dụ t = 2 (tối đa 3 khóa mỗi node), phương án chủ động, có số hiệu page:**

```
Chèn 10, 20, 30           Chèn 40: gốc đầy → tạo gốc mới (page 2), tách page 1 → page 3
                          rồi chèn 40 vào page 3

 p1 [10 20 30]  (gốc)                 p2 [20]  (gốc mới, meta.root_page = 2)
                                     /       \
                               p1 [10]     p3 [30 40]
                          ghi: p1, p2, p3, meta  → cây cao thêm 1 mức

Chèn 50                   Chèn 60: đi qua p2; con p3 đầy → tách p3 → page mới p4,
                          khóa giữa 40 lên p2; rồi chèn 60 vào p4

      p2 [20]                          p2 [20 40]
     /       \                        /    |     \
 p1 [10]  p3 [30 40 50]          p1 [10] p3 [30] p4 [50 60]
                          ghi: p3, p4, p2
```

**Chi phí trên đĩa của một insert:**
- Đọc: tối đa L page (đường từ gốc xuống lá).
- Ghi: 1 page lá nếu không tách. Mỗi lần tách thêm 2 page (node mới và cha); tách gốc thêm page gốc mới và meta.
- Mỗi lần tách tạo ra một node mới có t − 1 khóa, nên với n insert có không quá khoảng n/(t − 1) lần tách. Trung bình **chưa tới 1/(t − 1) lần tách mỗi insert** (với t = 16, dưới 0,07), tức chi phí ghi trung bình gần 1 page mỗi insert.

#### A7. Xóa (Delete)

**Phương án thay thế “xóa rồi sửa thiếu hụt”** (`FixUnderflow`, `REQ-BT-13`; phương án mặc định là phương án chủ động của giáo trình ở cuối mục này):
1. Tìm khóa. Nếu khóa nằm ở **node trong**, thay nó bằng **khóa đứng trước** (khóa lớn nhất của cây con bên trái, luôn nằm ở lá) rồi xóa khóa đó ở lá. Việc xóa vì vậy luôn bắt đầu ở lá.
2. Xóa khóa khỏi lá. Nếu lá còn ≥ t − 1 khóa thì xong.
3. **Thiếu hụt (underflow)**, lá còn t − 2 khóa:
   - **Mượn (borrow):** nếu node anh em kề bên có ≥ t khóa, xoay qua cha: khóa phân tách ở cha đi xuống node thiếu, khóa đầu (hoặc cuối) của anh em đi lên cha. Ghi 3 page: node thiếu, anh em, cha.
   - **Gộp (merge):** nếu anh em chỉ có t − 1 khóa, gộp *node thiếu + khóa phân tách ở cha + anh em* thành một node có (t − 2) + 1 + (t − 1) = 2t − 2 khóa. Một page được trả về free list. Cha mất một khóa và có thể thiếu hụt, lặp lại ở mức trên.
4. Nếu gốc còn 0 khóa và đúng 1 con, con đó trở thành gốc mới (`meta.root_page` đổi), page gốc cũ trả về free list. **Chiều cao chỉ giảm ở bước này.**

```pascal
procedure BorrowFromRight(x: PageID; i: integer);     { con c[i] thiếu, anh phải c[i+1] có >= t khóa }
var X, C, S: Node; j: integer;
begin
  X := DiskRead(x); C := DiskRead(X.c[i]); S := DiskRead(X.c[i + 1]);
  C.n := C.n + 1;
  C.key[C.n] := X.key[i]; C.value[C.n] := X.value[i];  { khóa phân tách đi xuống }
  if not C.leaf then C.c[C.n + 1] := S.c[1];
  X.key[i] := S.key[1]; X.value[i] := S.value[1];      { khóa nhỏ nhất của anh đi lên }
  for j := 1 to S.n - 1 do
  begin S.key[j] := S.key[j + 1]; S.value[j] := S.value[j + 1] end;
  if not S.leaf then for j := 1 to S.n do S.c[j] := S.c[j + 1];
  S.n := S.n - 1;
  DiskWrite(C); DiskWrite(S); DiskWrite(X)
end;

procedure Merge(x: PageID; i: integer);                 { gộp c[i] + key[i] + c[i+1] }
var X, C, S: Node; j: integer; sp: PageID;
begin
  X := DiskRead(x); C := DiskRead(X.c[i]);
  sp := X.c[i + 1]; S := DiskRead(sp);                  { nhớ số hiệu page của anh phải }
  C.key[C.n + 1] := X.key[i]; C.value[C.n + 1] := X.value[i];
  for j := 1 to S.n do
  begin C.key[C.n + 1 + j] := S.key[j]; C.value[C.n + 1 + j] := S.value[j] end;
  if not C.leaf then for j := 1 to S.n + 1 do C.c[C.n + 1 + j] := S.c[j];
  C.n := C.n + 1 + S.n;
  for j := i to X.n - 1 do
  begin X.key[j] := X.key[j + 1]; X.value[j] := X.value[j + 1] end;
  for j := i + 1 to X.n do X.c[j] := X.c[j + 1];
  X.n := X.n - 1;
  FreeNode(sp);                                         { page của anh phải vào free list: pager.Free }
  DiskWrite(C); DiskWrite(X);
  if (x = Meta.root) and (X.n = 0) then
  begin Meta.root := X.c[1]; FreeNode(x) end            { cây thấp đi 1 mức }
end;
```

**Ví dụ t = 2 (tối thiểu 1 khóa mỗi node), tiếp từ cây ở A6:**

```
Ban đầu                    Xóa 30: p3 rỗng (thiếu); anh phải p4 có 2 khóa ≥ t → MƯỢN
                           40 xuống p3, 50 lên p2            ghi: p3, p4, p2

      p2 [20 40]                    p2 [20 50]
     /    |     \                  /    |     \
 p1 [10] p3 [30] p4 [50 60]    p1 [10] p3 [40] p4 [60]

Xóa 10: p1 rỗng; anh p3 chỉ có 1 khóa = t − 1 → GỘP p1 + 20 + p3 thành p1 [20 40]
        p3 trả về free list; p2 mất khóa 20          ghi: p1, p2; free: p3

      p2 [50]
     /       \
 p1 [20 40]  p4 [60]
```

**Phương án chủ động của giáo trình** (mặc định, `B-TREE-DELETE` với các trường hợp 1, 2a/b/c, 3a/b; trường hợp 2b dùng khóa đứng sau): khi đi xuống, trước khi bước vào một con chỉ có t − 1 khóa thì mượn hoặc gộp trước, để node nào cũng có ít nhất t khóa lúc bị xóa, chỉ đi một lượt. **Xóa lười** (`REQ-BT-14`): không mượn, không gộp, chỉ gỡ node khi nó rỗng; nhanh hơn nhưng node ngày càng vơi và cận chiều cao ở A3 không còn đúng.

#### A8. Duyệt khoảng (Scan) và B+tree

**Scan trên B-tree:** dữ liệu nằm ở mọi mức, nên duyệt theo thứ tự giữa (trung thứ tự) phải **đi lên đi xuống**: hết một lá thì quay lên cha lấy khóa phân tách rồi xuống con kế tiếp. Code dùng stack các cặp (PageID, vị trí) thay đệ quy. Số page đọc vẫn O(L + K/B) nhưng các node trong bị đọc xen kẽ.

**B+tree khác B-tree ở ba điểm:**

| Điểm | B-tree | B+tree |
|---|---|---|
| Value nằm ở đâu | Mọi node | **Chỉ ở lá** |
| Node trong chứa gì | Khóa + value + con | Chỉ **khóa phân tách** + con |
| Duyệt khoảng | Đi lên đi xuống cây | Xuống lá đầu tiên rồi **đi theo liên kết lá** (`aux1`) |

- **Fanout lớn hơn nhiều:** mỗi mục node trong của B+tree chỉ tốn key 16 + con 8 + slot 2 = 26 B, nên `K_int = ⌊4056/26⌋ = 156` khóa, tức **157 con**; B-tree chỉ có 32 con mỗi node. Cây B+tree vì vậy thấp hơn.
- **Lá:** `K_leaf = ⌊(4096 − 40)/(16 + 100 + 2)⌋ = 34` bản ghi.
- **Tách lá:** khóa đầu của lá phải được **sao chép** lên cha (vẫn còn ở lá). Tách node trong thì khóa giữa **đi lên** như B-tree.
- **Quy tắc phân tách:** khóa k thuộc con `c[i]` khi `sep[i−1] ≤ k < sep[i]` (dấu ≤ ở bên trái, vì khóa phân tách có thể trùng khóa thật ở lá).
- **Lookup luôn đi tới lá:** đúng L lần `Fetch`, không có dừng sớm. Đây là lợi thế duy nhất của B-tree trong RQ3: khóa nóng nằm ở node trong được tìm thấy sớm hơn.
- **Số mức B+tree:** `L ≈ 1 + ⌈log_{fanout_trong}(số lá)⌉`, với số lá ≈ n / (fill × K_leaf).

#### A9. Độ đầy (fill factor) và ảnh hưởng đến chiều cao

**Định nghĩa:** fill = byte dữ liệu thật / (số page × 4096), xấp xỉ bằng số khóa trung bình mỗi node chia cho sức chứa.

| Cách nạp dữ liệu | Fill kỳ vọng | Lý do |
|---|---|---|
| Insert khóa ngẫu nhiên, split 50/50 | ≈ ln 2 ≈ **69%** | Kết quả phân tích của Yao (1978): node mới tách đầy 50%, dần đầy lên đến lúc tách lại; trạng thái ổn định trung bình ≈ 69% |
| Insert khóa tăng dần, split 50/50 | ≈ **50%** | Khóa mới luôn vào node ngoài cùng bên phải; nửa trái sau khi tách không bao giờ được chèn thêm |
| Insert tăng dần, split lệch 90/10 | ≈ **90%** | Node trái giữ 90% khi tách |
| Bulk-load từ dữ liệu đã sắp xếp | Theo mục tiêu (mặc định **90%**) | Dựng cây từ dưới lên, điền từng node đến mức mục tiêu |

**Số mức dự đoán** với n = 10⁷, giả định mọi node có cùng độ đầy (ước lượng thô, RQ1 và RQ3 sẽ kiểm chứng):

| Tình huống | Fill | Con trung bình mỗi node B-tree | B-tree (số mức) | B+tree (số mức) |
|---|---|---|---|---|
| Node đầy hoàn toàn (cận dưới) | 100% | 32 | **5** | **4** |
| Insert ngẫu nhiên | 69% | ≈ 22 | **6** | **4** |
| Insert tuần tự, split 50/50 | 50% | ≈ 16 | **6** | **5** |
| Bulk-load hoặc split 90/10 | 90% | ≈ 29 | **5** | **4** |

Cách tính B-tree: L ≈ ⌈log_{c}(n)⌉ với c là số con trung bình, ví dụ log₂₂(10⁷) ≈ 5,2 nên 6 mức. Cách tính B+tree: số lá = n / (fill × 34), rồi L = 1 + ⌈log_{fill × 157}(số lá)⌉, ví dụ fill 50%: 588 nghìn lá, fanout ≈ 79, 79³ ≈ 493 nghìn < 588 nghìn nên cần 4 mức node trong, L = 5.

Ghi chú: ví dụ “B-tree 5 mức, B+tree 4 mức” trên slide giả định node đầy. Với insert ngẫu nhiên, khoảng cách dự kiến là **2 mức** (6 so với 4). Đây là một kết quả đáng chú ý cần kiểm chứng ở RQ1 và RQ3.

#### A10. Bảng công thức

| Ký hiệu | Ý nghĩa | Giá trị chuẩn |
|---|---|---|
| P | Kích thước page | 4096 B |
| H | Header page | 40 B |
| k, v | Kích thước key, value | 16 B, 100 B |
| 8, 2 | Con trỏ con (PageID), một slot | 8 B, 2 B |
| K | Số khóa tối đa vừa một node B-tree: ⌊(P − H)/(k + v + 8 + 2)⌋ | 32 |
| t | Bậc tối thiểu: ⌊(K + 1)/2⌋ | 16 |
| 2t − 1 | Số khóa tối đa dùng thực tế | 31 |
| K_int, K_leaf | Sức chứa node trong, lá B+tree: ⌊(P − H)/(k + 8 + 2)⌋, ⌊(P − H)/(k + v + 2)⌋ | 156, 34 |
| n | Số khóa (bản ghi) | 10⁷ |
| L | Số mức (chiều cao trong spec) | 5–6 (B-tree), 4–5 (B+tree) |
| f | Fill factor | 50–90% |

| Công thức | Dùng cho |
|---|---|
| ⌈log_{2t}(n + 1)⌉ ≤ L ≤ ⌊log_t((n + 1)/2)⌋ + 1 | Cận số mức B-tree (RQ1) |
| Page đọc mỗi lookup cache lạnh ≤ L (B-tree), = L (B+tree) | Kiểm tra hợp lý `REQ-BENCH-05` |
| Page đọc khi quét K bản ghi B+tree ≤ L + ⌈K / (f · K_leaf)⌉ | RQ3 |
| Số lần tách trung bình mỗi insert < 1/(t − 1) | RQ1, RQ2 |
| Write amplification khi mỗi lần sửa phải ghi cả page ≈ P / (k + v) = 4096/116 ≈ 35 | RQ5 (giảm khi nhiều lần sửa cùng page trong một batch, ví dụ phân phối Zipf) |
| Space amplification = FileBytes / (n · (k + v)) ≈ P / (K · (k + v)) · 1/f + page free | RQ5, RQ6. Khớp định nghĩa `space_amp` ở mục 6.2. B-tree fill 69%: 4096/(31 × 116) / 0,69 ≈ 1,65; chỉ tính 1/f (≈ 1,45) là bỏ sót phần header, slot và con trỏ trong page |

#### A11. Ánh xạ giáo trình ↔ code Go ↔ đĩa

| Trong giáo trình | Trong code Go | Trên đĩa |
|---|---|---|
| `DiskRead(x)` | `f := pool.Fetch(id)` (pin) … `pool.Unpin(f, false)` | `pread` tại `id × P` nếu miss |
| `DiskWrite(x)` | `pool.Unpin(f, true)` (đánh dirty) | `pwrite` khi frame bị đẩy ra hoặc khi `Flush()` |
| `AllocateNode` | `pool.NewPage()` → `pager.Alloc()` | Lấy page từ free list hoặc nối thêm cuối file |
| `FreeNode(x)` | `pool.FreePage(id)` → `pager.Free(id)` | Page vào chuỗi free list |
| `T.root` | `meta.RootPage` | Trường `root_page` của page 0 |
| `x.n`, `x.leaf` | `page.CellCount(buf)`, `page.IsLeaf(buf)` | Header byte 2–3, byte 1 |
| `x.key[i]`, `x.value[i]` | `page.KeyAt(buf, i−1)`, `page.ValueAt(buf, i−1)` | Cell trỏ bởi slot thứ i − 1 |
| `x.c[i]` (i ≤ n), `x.c[n+1]` | `page.ChildAt(buf, i−1)`, `page.RightChild(buf)` | 8 B đầu của cell; `aux1` trong header |
| Đệ quy theo đường đi | Vòng lặp + stack `[]pathEntry{pageID, index}` | Các page trên đường đi đang được pin |

Tài liệu đọc thêm cho phần A: Cormen và cộng sự, *Introduction to Algorithms*, chương B-tree (định nghĩa, chứng minh chiều cao, SplitChild, InsertNonFull, các trường hợp delete); Comer (1979) cho B+tree và B*-tree; Yao (1978), *On random 2–3 trees*, Acta Informatica 9, cho fill ≈ 69%; Graefe (2011) cho các kỹ thuật cài đặt thực tế.

#### Phần B. Hình minh họa vật lý

#### Hình 1. Đường đi của một thao tác từ index xuống ổ đĩa

```
 btree.Get(key)
     │  cần page 57
     ▼
 bufferpool.Fetch(57) ──── page 57 có trong pool? ──── có ──▶ trả frame, pin++   (HIT: không I/O)
     │ không (MISS)
     ▼
 chọn nạn nhân bằng Clock ── nạn nhân dirty? ── có ──▶ pager.WritePage(id cũ)  → pwrite(fd, frame, id_cũ × 4096)
     │
     ▼
 pager.ReadPage(57, frame.Data)
     │  IOStats.Reads++   (đây là "page read" vật lý mà đề tài đếm)
     ▼
 pread(fd, buf, 4096, offset = 57 × 4096 = 233 472)          ← syscall của Go: (*os.File).ReadAt
     │
     ▼
 Page cache của Linux ── có sẵn? ── có ──▶ copy từ RAM, không chạm SSD
     │ không (cache lạnh, sau khi drop_caches)
     ▼
 SSD: đọc 1 block 4 KB                                         ← O_DIRECT bỏ qua tầng page cache này
```

Ghi chú: `Flush()` = `FlushAll()` (pwrite mọi frame dirty) rồi `pager.Sync()` (fsync), lúc đó page cache mới được ép xuống SSD.

#### Hình 2. Một index là một file, chia thành các page liền nhau

```
 file: results/data/r-0142/btree.db      (page_size = 4096)

 offset (byte):  0        4096      8192      12288     16384     20480     24576    ...  N×4096
                 ┌─────────┬─────────┬─────────┬─────────┬─────────┬─────────┬─────────┬─────┐
 page id:        │    0    │    1    │    2    │    3    │    4    │    5    │    6    │ ... │
                 │  META   │  node   │  node   │  FREE   │  node   │  node   │  FREE   │     │
                 │         │ (gốc)   │ (trong) │ ─────┐  │ (trong) │  (lá)   │  ◀──┐   │     │
                 └─────────┴─────────┴─────────┴──────┼──┴─────────┴─────────┴─────┼───┴─────┘
                      │                               └──────── free list ─────────┘
                      │  meta.freelist_head = 6 → page 6.aux1 = 3 → page 3.aux1 = 0 (hết)
                      ▼
               magic "BTDB", engine=btree, page_size=4096, key_size=16, value_size=100,
               root_page=1, height=3, record_count, freelist_head=6, options_hash
```

- Vị trí page trong file **không theo thứ tự logic** của cây: gốc có thể ở page 1, con của nó ở page 4, 2, 5… tùy thứ tự cấp phát. Đó là lý do một lookup cache lạnh là các lần đọc **ngẫu nhiên** trên SSD.
- `Alloc()` lấy page đầu free list (page 6, rồi 3); hết free list mới nối thêm page ở cuối file (`NumPages++`).

#### Hình 3. Bên trong một page: slotted page 4096 byte

Ví dụ một node B-tree đang chứa 31 khóa (đầy, 2t − 1 với t = 16), mỗi cell = con trái 8 B + key 16 B + value 100 B = 124 B:

```
 byte  0                40          102                       252                                  4096
       ┌────────────────┬───────────┬─────────────────────────┬────────────────────────────────────┐
       │ HEADER 40 B    │ SLOT ARRAY│      FREE SPACE         │            CELL AREA                │
       │ type=2 (btree) │ 31 × 2 B  │        150 B            │  31 cell × 124 B = 3 844 B          │
       │ flags=0        │ ──────▶   │                         │                          ◀──────    │
       │ cell_count=31  │ (tăng dần │                         │ (cell mới chèn ở đầu vùng cell)     │
       │ free_start=102 │  theo     │                         │                                     │
       │ free_end=252   │  khóa)    │                         │                                     │
       │ page_id=57     │           │                         │                                     │
       │ aux1 = con phải│           │                         │                                     │
       │ checksum CRC32C│           │                         │                                     │
       └────────────────┴───────────┴─────────────────────────┴────────────────────────────────────┘

 slot[i] = offset (u16) của cell thứ i theo thứ tự khóa      ví dụ slot[0] = 3972 → cell tại byte 3972..4095

 một cell (B-tree):   ┌──────────────┬────────────────────┬──────────────────────────────┐
                      │ child  u64   │ key    16 B         │ value      100 B             │
                      │ (0 nếu là lá)│ big-endian          │                              │
                      └──────────────┴────────────────────┴──────────────────────────────┘
```

Cell của các cấu trúc khác dùng cùng header và slot array, chỉ khác nội dung cell:

| Loại page (`page_type`) | Nội dung một cell | `aux1` |
|---|---|---|
| 2 `btree_node` | child u64 + key + value | con phải nhất |
| 3 `bpt_internal` | child u64 + key (khóa phân tách) | con phải nhất |
| 4 `bpt_leaf` | key + value | page lá kế tiếp (0 = hết) |
| 5 `hash_dir` | mảng page id bucket (không dùng slot, mỗi mục 8 B) | page directory kế tiếp |
| 6 `hash_bucket` | key + value | page overflow (0 = không có); `aux2` = local depth |
| 7 `sst_data` | key + flag tombstone + value | page dữ liệu kế tiếp trong cùng SSTable |
| 8 `sst_index` | key đầu tiên + page id của page dữ liệu | — |
| 9 `sst_bloom` | mảng bit Bloom filter | page bloom kế tiếp |

#### Hình 4. Buffer pool trong RAM

```
 page table (map[PageID]frameIdx)          arena []byte = pool_frames × 4096, cấp phát 1 lần
 ┌──────────┬───────┐                      ┌──────────────┬──────────────┬──────────────┬──────────────┐
 │ page 1   │ → 0   │                      │  frame 0     │  frame 1     │  frame 2     │  frame 3     │
 │ page 57  │ → 2   │                      │  page 1      │  page 4      │  page 57     │  page 5      │
 │ page 4   │ → 1   │                      │  pin=1 ref=1 │  pin=0 ref=0 │  pin=1 ref=1 │  pin=0 ref=1 │
 │ page 5   │ → 3   │                      │  dirty=0     │  dirty=1     │  dirty=0     │  dirty=0     │
 └──────────┴───────┘                      └──────────────┴──────▲───────┴──────────────┴──────────────┘
                                                                  │
                                                    kim Clock ────┘
   Fetch(page 9) bị miss:
   kim ở frame 1: pin=0, ref=0  → chọn frame 1 làm nạn nhân
   frame 1 dirty → pwrite page 4 xuống offset 4×4096 (DirtyWritebacks++)
   pread page 9 vào frame 1, page table: xóa page 4, thêm page 9 → 1; pin=1, ref=1
```

- Frame đang pin (đang được cấu trúc giữ, ví dụ cả đường từ gốc xuống lá khi split) không bao giờ bị chọn.
- Với 10 triệu bản ghi và buffer pool 5% dữ liệu (khoảng 14 200 frame), toàn bộ node trong của B-tree thường nằm gọn trong pool, nên một lookup chủ yếu chỉ miss ở lá.

#### Hình 5. Cây logic và vị trí vật lý

```
 Logic (B-tree, 3 mức)                               Vật lý (file btree.db)

                 [page 1]                            offset:  4096  8192  16384  20480  28672  32768
               /    |     \                                   ┌────┬────┬─────┬─────┬─────┬─────┐
        [page 4] [page 9] [page 2]                   page id: │ 1  │ 2  │  4  │  5  │  7  │  8  │ …  page 9 @ 36864
         /   \      ...     /   \                             │gốc │trong│trong│ lá │ lá  │ lá  │
   [page 5] [page 7]   [page 8] [page 11]                     └────┴────┴─────┴─────┴─────┴─────┘

 Lookup cache lạnh tới page 7: pread @4096 → pread @16384 → pread @28672   = 3 page read = số mức L
```

#### Hình 6. Mỗi cấu trúc sắp xếp page thế nào

```
 B+tree (bplustree.db)
   node trong:  [1]─┬─[3]─┬─▶ lá
                    └─[6]─┘
   chuỗi lá qua aux1:  [5] ─▶ [8] ─▶ [2] ─▶ [10] ─▶ 0        Scan = xuống lá đầu rồi đi theo aux1

 Extendible hash (exthash.db), global_depth = 2
   directory (page 1, hash_dir):   [00]→12   [01]→14   [10]→12   [11]→15
                                     │                    │
   bucket page 12 (local_depth=1) ◀──┴────────────────────┘     hai mục cùng trỏ một bucket
   bucket page 14 (local_depth=2)     bucket page 15 (local_depth=2) ─aux1─▶ overflow page 20

 LSM-tree
   RAM:   memtable (skip list)                             không nằm trong file, không qua buffer pool
   lsm.wal  (file riêng, chỉ append, cắt sau mỗi lần flush memtable)
   lsm.db:
     page 0 META: danh sách SSTable theo level
                  L0: [sst#7: data 30..41, index 42, bloom 43] [sst#8: data 44..55, index 56, bloom 57]
                  L1: [sst#5: data 100..399, index 400..401, bloom 402..404]
     một SSTable = một dãy page liền nhau được ghi tuần tự một lần, không bao giờ sửa tại chỗ
     compaction đọc các SSTable cũ, ghi SSTable mới, trả page cũ về free list
```

Điểm khác biệt vật lý quan trọng cho RQ5: B-tree và B+tree **ghi đè page tại chỗ** ở vị trí ngẫu nhiên; LSM chỉ **ghi tuần tự** các dãy page mới (WAL và SSTable). Đây là nguồn gốc khác biệt về write amplification và mẫu I/O mà thí nghiệm đo được.

### 5.1 Pager (`storage/pager`)

```go
type PageID uint64

type Pager interface {
    PageSize() int
    ReadPage(id PageID, dst []byte) error   // len(dst) == PageSize
    WritePage(id PageID, src []byte) error
    Alloc() (PageID, error)                 // ưu tiên lấy từ free list
    Free(id PageID) error
    Sync() error                            // fsync file
    NumPages() uint64
    FileBytes() int64
    IOStats() IOStats
    Close() error
}

type IOStats struct {
    Reads, Writes, Syncs uint64
    BytesRead, BytesWritten uint64
}
```

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-PAGER-01 | Đọc/ghi page kích thước cố định ∈ {4096, 8192, 16384} tại offset `id × PageSize` | Ghi rồi đọc lại cùng id trả đúng byte; kích thước khác các giá trị trên bị từ chối khi mở | T-PAGER-01, T-PAGER-02 |
| REQ-PAGER-02 | Page 0 dành cho meta (`DEC-04`); `Alloc` không bao giờ trả 0 | Gọi `Alloc` 10.000 lần không trả 0, không trả trùng | T-PAGER-03 |
| REQ-PAGER-03 | Free list: `Free(id)` đưa page vào danh sách; `Alloc` lấy lại page đã free trước khi mở rộng file; free list lưu bền trong file (chuỗi page free) | Free 10 page rồi Alloc 10 lần: nhận đúng 10 page đó, `NumPages` không tăng; mở lại file sau `Close` vẫn giữ free list | T-PAGER-04, T-PAGER-05 |
| REQ-PAGER-04 | Đếm I/O chính xác: mỗi `ReadPage` tăng `Reads` 1 và `BytesRead` thêm PageSize; tương tự cho ghi; mỗi `Sync` tăng `Syncs` 1 | Sau k lần đọc và m lần ghi, `IOStats` đúng bằng k, m | T-PAGER-06 |
| REQ-PAGER-05 | Đọc page chưa từng ghi (id < NumPages) trả toàn byte 0; đọc id ≥ NumPages trả `ErrPageOutOfRange` | | T-PAGER-07 |
| REQ-PAGER-06 | Tuỳ chọn `O_DIRECT` (Linux) với buffer căn 4096 byte; mặc định tắt | Bật cờ trên Linux không lỗi; trên hệ khác trả lỗi rõ ràng | T-PAGER-08 |

### 5.2 Page codec (`storage/page`)

Header chung 40 byte, little-endian:

| Offset | Kích thước | Trường | Ghi chú |
|---|---|---|---|
| 0 | 1 | `page_type` | 0 free, 1 meta, 2 btree_node, 3 bpt_internal, 4 bpt_leaf, 5 hash_dir, 6 hash_bucket, 7 sst_data, 8 sst_index, 9 sst_bloom, 10 freelist, 11 overflow |
| 1 | 1 | `flags` | bit 0: is_leaf |
| 2 | 2 | `cell_count` | |
| 4 | 2 | `free_start` | cuối mảng slot |
| 6 | 2 | `free_end` | đầu vùng cell |
| 8 | 8 | `page_id` | tự kiểm tra |
| 16 | 8 | `aux1` | con phải nhất / lá kế tiếp / overflow kế tiếp / local depth |
| 24 | 8 | `aux2` | dự trữ theo cấu trúc |
| 32 | 4 | `checksum` | CRC32C của page với trường này = 0 |
| 36 | 4 | dự trữ | |
| 40 | 2 × n | mảng slot | offset của từng cell, theo thứ tự khóa |

Meta page (page 0) dùng chung header 40 byte ở trên (`page_type = 1`, có checksum); các trường meta bắt đầu từ byte 40, little-endian:

| Offset | Kích thước | Trường | Ghi chú |
|---|---|---|---|
| 40 | 4 | `magic` | `"BTDB"` |
| 44 | 2 | `format_version` | 1 |
| 46 | 1 | `engine` | 1 btree, 2 bplustree, 3 exthash, 4 lsm |
| 47 | 1 | dự trữ | |
| 48 | 4 | `page_size` | 4096, 8192 hoặc 16384 |
| 52 | 2 | `key_size` | 16 |
| 54 | 2 | `value_size` | 100 |
| 56 | 8 | `root_page` | cây: page gốc; cấu trúc khác: 0 |
| 64 | 4 | `height` | số mức L (mục 5.0, A3); cấu trúc khác: 0 |
| 68 | 4 | dự trữ | |
| 72 | 8 | `record_count` | |
| 80 | 8 | `freelist_head` | 0 = rỗng |
| 88 | 8 | `freelist_count` | số page trong free list |
| 96 | 32 | `options_hash` | SHA-256 của `options` đã chuẩn hóa (`REQ-CFG-02`) |
| 128 | … | trường riêng | Hash: `global_depth` u8 tại 128, `dir_first_page` u64 tại 136, `dir_page_count` u64 tại 144. LSM: `sst_count` u16 tại 128, từ 136 là mảng mô tả SSTable 96 byte mỗi bảng (level, table_id, page dữ liệu đầu, page index đầu và số lượng, page bloom đầu và số lượng, record_count, khóa nhỏ nhất, khóa lớn nhất) |

Với page 4096 B, mảng mô tả SSTable chứa tối đa ⌊(4096 − 136)/96⌋ = 41 bảng, đủ cho `L0Trigger` = 4 cộng `TieringRuns` = 4. Vượt quá thì `REQ-CFG-01` từ chối cấu hình.

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-PAGE-01 | Encode/decode header và cell không mất mát | Round-trip ngẫu nhiên 10.000 page cho ra byte giống hệt | T-PAGE-01 |
| REQ-PAGE-02 | Chèn cell vào vị trí i giữ mảng slot theo thứ tự; xóa cell cập nhật slot; `Compact()` dồn vùng cell, không đổi nội dung logic | Sau chuỗi chèn/xóa ngẫu nhiên, đọc tuần tự slot cho đúng thứ tự mong đợi | T-PAGE-02, T-PAGE-03 |
| REQ-PAGE-03 | Báo `ErrPageFull` khi không đủ chỗ; `FreeSpace()` chính xác | | T-PAGE-04 |
| REQ-PAGE-04 | Checksum: ghi tính CRC32C, đọc kiểm tra; sai thì `ErrChecksum` | Lật một bit bất kỳ thì đọc báo lỗi | T-PAGE-05 |
| REQ-PAGE-05 | Hàm tính sức chứa theo cấu trúc (mục 5.5, 5.6) trả đúng công thức | Với page 4096, key 16, value 100: B-tree K = 32, t = 16; B+tree internal K = 156 (fanout 157), leaf K = 34 | T-PAGE-06 |
| REQ-PAGE-06 | Encode/decode meta page đúng bảng offset ở trên; mở file có `magic`, `format_version`, `page_size`, `key_size`, `value_size` hoặc `engine` không khớp cấu hình thì báo lỗi rõ | Round-trip meta của cả 4 engine cho ra byte giống hệt; sửa một byte `magic` thì `Open` trả `ErrBadMeta` | T-PAGE-07 |

### 5.3 Buffer pool (`storage/bufferpool`)

```go
type Frame struct {
    ID    pager.PageID
    Data  []byte   // cắt từ một arena []byte cấp phát một lần
    // pin, dirty, ref là trạng thái nội bộ
}

type Pool interface {
    Fetch(id pager.PageID) (*Frame, error)   // pin++; miss thì đọc qua pager
    NewPage() (*Frame, error)                // Alloc + frame trắng, đã pin, dirty
    Unpin(f *Frame, dirty bool)
    FlushAll() error                         // ghi mọi dirty frame, không fsync
    FreePage(id pager.PageID) error          // page không còn được dùng
    Stats() PoolStats
}

type PoolStats struct {
    Fetches, Hits, Misses, Evictions, DirtyWritebacks uint64
}
```

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-BP-01 | Số frame cố định, cấp phát một arena duy nhất lúc khởi tạo | Không cấp phát bộ nhớ trên đường `Fetch` khi hit (`testing.AllocsPerRun` = 0) | T-BP-01 |
| REQ-BP-02 | Thay thế bằng thuật toán Clock: kim quay, bỏ qua frame đang pin, xóa bit tham chiếu trước khi chọn | Kịch bản 3 frame có thứ tự truy cập định trước cho đúng nạn nhân mong đợi | T-BP-02 |
| REQ-BP-03 | Không bao giờ đẩy ra frame có pin > 0; mọi frame đều pin thì `ErrNoFreeFrame` | Pin cả 3 frame rồi Fetch page thứ 4 trả lỗi | T-BP-03 |
| REQ-BP-04 | Frame dirty bị đẩy ra phải được ghi xuống trước khi tái sử dụng | Sửa page, ép evict, đọc trực tiếp từ pager thấy nội dung mới | T-BP-04 |
| REQ-BP-05 | Thống kê: mỗi `Fetch` tăng `Fetches`; hit hoặc miss tăng đúng một trong hai; `Misses` = số lần đọc pager do pool gây ra | `Hits + Misses == Fetches`; `Misses` khớp chênh lệch `IOStats.Reads` | T-BP-05 |
| REQ-BP-06 | Chế độ debug (build tag `debug`): frame bị evict được ghi đè byte rác; `Unpin` khi pin = 0 thì panic | Dùng frame sau khi unpin bị phát hiện trong test | T-BP-06 |
| REQ-BP-07 | Pin count của mọi frame về 0 sau mỗi thao tác của index (kiểm tra bởi `check.Pool`) | | T-CHK-05 |

### 5.4 Interface chung (`index`)

```go
type Index interface {
    Get(key []byte) (value []byte, found bool, err error)   // value là bản sao
    Put(key, value []byte) error                             // khóa đã có thì ghi đè
    Delete(key []byte) (found bool, err error)
    Scan(start, end []byte, fn func(k, v []byte) bool) error // [start, end), tăng dần; fn trả false để dừng
    Flush() error                                            // DEC-06
    Stats() Stats
    Check() error                                            // invariant checker
    Close() error
}

type Stats struct {
    Engine        string
    Records       uint64
    Height        int      // số mức L (gốc = mức 1); 0 nếu không áp dụng
    Pages         uint64
    FillFactor    float64  // byte dữ liệu / (số page dữ liệu × page size)
    MinDegreeT    int      // chỉ cho B-tree, B+tree
    Splits, Merges, Borrows, Redistributions uint64
    DirDoublings, BucketSplits uint64        // hash
    Flushes, Compactions, CompactedBytes uint64 // LSM
    FileBytes, LiveBytes int64
}

var (
    ErrNotSupported = errors.New("index: operation not supported") // Scan của hash
    ErrKeySize      = errors.New("index: wrong key size")
    ErrValueSize    = errors.New("index: wrong value size")
)
```

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-IDX-01 | Ngữ nghĩa Get/Put/Delete giống `map[string][]byte` | Differential test (`REQ-TH-01`) không lệch | T-TH-01 |
| REQ-IDX-02 | `Scan` trả các cặp trong `[start, end)` theo thứ tự tăng dần, `end = nil` nghĩa là đến hết; hash trả `ErrNotSupported` | So với model đã sắp xếp | T-TH-02 |
| REQ-IDX-03 | Kiểm tra kích thước key/value theo cấu hình; sai trả `ErrKeySize` / `ErrValueSize`, không thay đổi dữ liệu | | T-IDX-01 |
| REQ-IDX-04 | `Close` rồi mở lại cùng file và cùng cấu hình: mọi dữ liệu đã `Flush` còn nguyên | Load 100.000 bản ghi, Flush, Close, mở lại, so với model | T-TH-04 |
| REQ-IDX-05 | `index.Open(cfg)` dựng đúng cấu trúc từ trường `engine` và `options` của cấu hình (mục 7.1); engine lạ trả lỗi | Mở mỗi engine hợp lệ thành công; engine lạ báo lỗi | T-IDX-02 |
| REQ-IDX-06 | `Get` không trả slice trỏ vào frame của buffer pool | Sửa slice trả về không làm thay đổi dữ liệu trong index | T-IDX-03 |

### 5.5 B-tree (`btree`)

**Sức chứa node** (`DEC-02`): với page size P, header H = 40, key k, value v, con trỏ 8 byte, slot 2 byte:
`K = ⌊(P − H) / (k + v + 8 + 2)⌋` (con trỏ con phải nhất nằm trong trường `aux1` của header, nên không trừ thêm), bậc tối thiểu `t = ⌊(K + 1) / 2⌋`, số khóa tối đa mỗi node dùng thực tế `= 2t − 1` (≤ K).

**Bất biến** (kiểm tra bởi `check.BTree`):
1. Khóa trong mỗi node tăng ngặt.
2. Mọi node trừ gốc có từ t − 1 đến 2t − 1 khóa (nới lỏng theo phương án, xem bảng dưới).
3. Node trong có số con = số khóa + 1; khóa thứ i phân tách khoảng khóa của con i và con i + 1.
4. Mọi lá cùng độ sâu.
5. `Records` bằng tổng số khóa; không page nào được tham chiếu hai lần; mọi page dùng đều không nằm trong free list.

```go
type TreeOptions struct {
    SplitTiming SplitTiming   // Preemptive (mặc định, theo bài giảng) | OnOverflow
    SplitRatio  SplitRatio    // Even5050 (mặc định) | Skewed9010
    Overflow    Overflow      // SplitNow (mặc định) | RedistributeFirst
    Delete      DeletePolicy  // Preemptive (mặc định, theo bài giảng) | FixUnderflow | Lazy
    NodeSearch  NodeSearch    // Binary (mặc định) | Linear
}
```

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-BT-01 | Search từ gốc, dừng ngay khi gặp khóa ở node trong | Số `Fetch` của một lookup trúng khóa ở gốc = 1 | T-BT-01 |
| REQ-BT-02 | Insert khóa mới; khóa đã có thì ghi đè value tại chỗ | | T-BT-02 |
| REQ-BT-03 | Delete với đủ trường hợp: khóa ở lá; khóa ở node trong (thay bằng khóa đứng trước hoặc sau); mượn khóa từ node anh em; gộp hai node; giảm chiều cao khi gốc rỗng | Mỗi trường hợp có một test dựng cây nhỏ (t = 2, 3) và kiểm tra hình dạng cây sau thao tác | T-BT-03a..e |
| REQ-BT-04 | Scan duyệt trung thứ tự với stack đường đi, không dùng đệ quy sâu | Scan khớp model; số frame pin tối đa trong lúc scan ≤ chiều cao + 1 | T-BT-04 |
| REQ-BT-05 | Số mức L thỏa ⌈log_{2t}(n + 1)⌉ ≤ L ≤ ⌊log_t((n + 1)/2)⌋ + 1 (mục A3) với mọi phương án trừ `Lazy` | Property test trên chuỗi insert ngẫu nhiên | T-BT-05 |
| REQ-BT-06 | Thống kê `Splits`, `Merges`, `Borrows`, `Redistributions` đếm đúng | Kịch bản định trước cho số đếm biết trước | T-BT-06 |
| REQ-BT-07 | Bulk-load từ một iterator đã sắp xếp, dựng cây từ dưới lên với fill mục tiêu (mặc định 90%); node cuối mỗi mức được cân bằng với node bên cạnh để giữ bất biến 2 | Bulk-load 1 triệu khóa: `Check()` sạch, fill trong khoảng mục tiêu ± 2%; iterator không sắp xếp thì trả lỗi | T-BT-07 |
| REQ-BT-10 | `SplitTiming = OnOverflow`: chèn vào lá rồi tách ngược lên theo stack đường đi khi node vượt 2t − 1 khóa (mặc định `Preemptive` là thủ tục một lượt của bài giảng, tách mọi node đầy trước khi bước vào) | Bất biến giữ nguyên; trên cùng chuỗi insert, số split ≤ phương án `Preemptive` | T-BT-10 |
| REQ-BT-11 | `SplitRatio = Skewed9010`: khi khóa mới lớn hơn mọi khóa của node ngoài cùng bên phải ở mức đó, tách sao cho node trái giữ khoảng 90% số khóa. **Nới lỏng bất biến 2** cho node ngoài cùng bên phải mỗi mức (có thể ít hơn t − 1 khóa); các node khác giữ nguyên bất biến (xem `OQ-01`) | Insert tuần tự 1 triệu khóa cho fill ≥ 85%; `Check()` với cờ nới lỏng sạch | T-BT-11 |
| REQ-BT-12 | `Overflow = RedistributeFirst`: node tràn chuyển khóa qua anh em kề cận nếu anh em chưa đầy (cập nhật khóa phân tách ở cha); chỉ split khi cả hai đầy | Insert ngẫu nhiên cho fill cao hơn phương án mặc định; `Redistributions` > 0 | T-BT-12 |
| REQ-BT-13 | `Delete = FixUnderflow`: xóa ở lá rồi sửa thiếu hụt ngược lên (mượn hoặc gộp) theo stack đường đi (mặc định `Preemptive` là `B-TREE-DELETE` một lượt của bài giảng, bảo đảm node con sắp bước vào có ít nhất t khóa) | Bất biến giữ nguyên; ví dụ mục 5.0 A7 cho đúng hình dạng cây | T-BT-13 |
| REQ-BT-14 | `Delete = Lazy`: xóa khóa, không mượn, không gộp; node rỗng (trừ gốc) bị gỡ khỏi cha và trả page về free list. **Nới lỏng bất biến 2** thành “mọi node trừ gốc có ≥ 1 khóa” | Sau 50% insert / 50% delete, `Check()` với cờ nới lỏng sạch; mọi lá vẫn cùng độ sâu | T-BT-14 |
| REQ-BT-15 | `NodeSearch = Linear`: tìm tuyến tính trong node; kết quả giống hệt `Binary` | Differential giữa hai phương án trên cùng chuỗi thao tác | T-BT-15 |
| REQ-BT-16 | Mọi tổ hợp `TreeOptions` hợp lệ qua differential test và fuzz | Ma trận test chạy đủ tổ hợp | T-TH-05 |

### 5.6 B+tree (`bplustree`)

**Sức chứa**: node trong `K_int = ⌊(P − H) / (k + 8 + 2)⌋` (con phải nhất trong `aux1`); lá `K_leaf = ⌊(P − H) / (k + v + 2)⌋`. Bậc tối thiểu tính riêng cho node trong và lá theo cùng quy tắc `t = ⌊(K + 1)/2⌋`.

**Bất biến bổ sung**: dữ liệu chỉ ở lá; khóa ở node trong là khóa phân tách (có thể không còn tồn tại sau delete); chuỗi lá liên kết qua `aux1` theo thứ tự khóa tăng dần, lá cuối có `aux1 = 0`; duyệt chuỗi lá cho đúng toàn bộ khóa theo thứ tự.

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-BPT-01 | Get/Put/Delete như `REQ-IDX-01`; mọi lookup đi đến lá | Số `Fetch` của mỗi lookup = chiều cao | T-BPT-01 |
| REQ-BPT-02 | Split lá sao chép khóa đầu của lá phải lên cha; split node trong đẩy khóa giữa lên | | T-BPT-02 |
| REQ-BPT-03 | Scan đi xuống lá đầu tiên ≥ start rồi theo liên kết lá | Số page đọc của scan K bản ghi ≤ chiều cao + ⌈K / K_leaf⌉ + 1 | T-BPT-03 |
| REQ-BPT-04 | Dùng chung `TreeOptions` với B-tree; mỗi phương án có cùng ngữ nghĩa như `REQ-BT-10..15`, áp cho lá và node trong | | T-BPT-04 |
| REQ-BPT-05 | Bulk-load như `REQ-BT-07`, liên kết lá đúng | | T-BPT-05 |
| REQ-BPT-06 | Merge/borrow ở lá cập nhật liên kết lá và khóa phân tách ở cha | Chuỗi lá đúng sau 1 triệu thao tác hỗn hợp | T-BPT-06 |

### 5.7 Extendible hash (`exthash`)

**Cấu trúc**: directory gồm 2^global_depth con trỏ page bucket, lưu trên các page `hash_dir` (đọc qua buffer pool, tính vào I/O); mỗi bucket là 1 hoặc 2 page (`BucketPages`), header lưu `local_depth`. Chỉ số bucket = `global_depth` bit thấp của FNV-1a 64 của khóa (`DEC-08`).

```go
type HashOptions struct {
    OnFull      BucketFull // SplitNow (mặc định) | OneOverflowPage
    BucketPages int        // 1 (mặc định) | 2
}
```

**Bất biến**: mọi khóa trong bucket có `local_depth` bit thấp giống nhau và khớp vị trí trong directory; `local_depth ≤ global_depth`; số mục directory trỏ tới một bucket = 2^(global_depth − local_depth); không khóa trùng.

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-HASH-01 | Get/Put/Delete như `REQ-IDX-01`; `Scan` trả `ErrNotSupported` | | T-HASH-01 |
| REQ-HASH-02 | Bucket đầy: nếu `local_depth < global_depth` thì tách bucket; nếu bằng thì nhân đôi directory rồi tách | `DirDoublings`, `BucketSplits` đếm đúng trong kịch bản định trước | T-HASH-02 |
| REQ-HASH-03 | `OnFull = OneOverflowPage`: bucket đầy lần đầu được nối thêm một page overflow; chỉ tách khi overflow cũng đầy | Lookup trên bucket có overflow đọc tối đa 1 page thêm | T-HASH-03 |
| REQ-HASH-04 | Delete không thu nhỏ directory (ghi rõ trong báo cáo) | | T-HASH-04 |
| REQ-HASH-05 | Kết quả tất định: cùng chuỗi thao tác cho cùng file (so sánh checksum từng page) | | T-HASH-05 |

### 5.8 LSM-tree (`lsm`)

**Cấu trúc**: memtable là skip list trong RAM (giới hạn `MemtableBytes`); WAL append-only (`DEC-06`); khi memtable đầy, flush thành một SSTable ở L0. SSTable gồm các page dữ liệu đã sắp xếp, một hoặc nhiều page index (khóa đầu của mỗi page dữ liệu), page Bloom filter. Tối đa 2 level: L0 (bảng có thể chồng lấn) và L1. Delete ghi tombstone. Mọi page SSTable đọc qua buffer pool.

```go
type LSMOptions struct {
    Compaction    Compaction // Leveling (mặc định) | Tiering
    BloomBitsKey  int        // 10 (mặc định) | 0 (tắt) | 5
    MemtableBytes int        // 8 MiB (mặc định) | 4 MiB
    L0Trigger     int        // số bảng L0 kích hoạt compaction, mặc định 4
    TieringRuns   int        // số run tối đa ở L1 khi Tiering, mặc định 4
}
```

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-LSM-01 | Get đọc theo thứ tự memtable → L0 (mới nhất trước) → L1; phiên bản mới nhất thắng; tombstone nghĩa là không tồn tại | Differential không lệch, kể cả khi cùng khóa bị ghi đè và xóa nhiều lần | T-LSM-01 |
| REQ-LSM-02 | Skip list: chèn, tìm, duyệt có thứ tự; chiều cao ngẫu nhiên với seed cố định | Property test so với model đã sắp xếp | T-LSM-02 |
| REQ-LSM-03 | WAL: mỗi `Put`/`Delete` append bản ghi; `Flush()` fsync WAL; WAL bị cắt sau khi memtable được flush thành SSTable | Byte WAL được tính vào `BytesWritten` | T-LSM-03 |
| REQ-LSM-04 | Bloom filter với số bit mỗi khóa cấu hình được, k hàm băm = round(bits × ln 2); `BloomBitsKey = 0` thì không tạo filter | Không có false negative; tỉ lệ false positive đo được nằm trong ± 50% giá trị lý thuyết với 10 bit | T-LSM-04 |
| REQ-LSM-05 | Leveling: khi L0 có `L0Trigger` bảng, trộn toàn bộ L0 với phần chồng lấn của L1 thành L1 mới không chồng lấn; tombstone bị bỏ khi ghi xuống L1 | Sau compaction, L1 sắp xếp, không chồng lấn; `Compactions`, `CompactedBytes` đúng | T-LSM-05 |
| REQ-LSM-06 | Tiering: L1 giữ tối đa `TieringRuns` run; khi đầy thì trộn tất cả thành một run | | T-LSM-06 |
| REQ-LSM-07 | Compaction đồng bộ (`DEC-09`); thời gian compaction được ghi vào chuỗi thời gian dưới dạng sự kiện | Sự kiện xuất hiện trong file timeseries | T-LSM-07 |
| REQ-LSM-08 | Scan trộn các nguồn bằng merge iterator (heap), bỏ phiên bản cũ và tombstone | Scan khớp model | T-LSM-08 |
| REQ-LSM-09 | Page SSTable cũ được trả về free list của pager sau compaction | `FileBytes` không tăng vô hạn trong workload W5 dài | T-LSM-09 |

### 5.9 Invariant checker (`check`)

| ID | Yêu cầu | Test |
|---|---|---|
| REQ-CHK-01 | `check.BTree`, `check.BPlusTree` kiểm tra mọi bất biến ở 5.5, 5.6; nhận cờ nới lỏng theo `TreeOptions` | T-CHK-01 |
| REQ-CHK-02 | `check.ExtHash` kiểm tra bất biến ở 5.7 | T-CHK-02 |
| REQ-CHK-03 | `check.LSM` kiểm tra: mỗi SSTable sắp xếp; L1 không chồng lấn khi Leveling; Bloom filter không có false negative cho mọi khóa trong bảng | T-CHK-03 |
| REQ-CHK-04 | Mỗi checker có test “cây hỏng cố ý”: sửa tay một page để vi phạm từng bất biến, checker phải báo lỗi đúng loại | T-CHK-04 |
| REQ-CHK-05 | `check.Pool` xác nhận mọi pin count = 0 | T-CHK-05 |

### 5.10 Test harness (`tests`, `internal/testutil`)

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-TH-01 | Differential test: sinh chuỗi Put/Get/Delete/Scan ngẫu nhiên theo seed, áp lên index và model (`map` + danh sách khóa sắp xếp), so từng kết quả | Chạy cho mọi engine và mọi tổ hợp Options; 1 triệu thao tác mỗi cấu hình trước khi đóng băng | T-TH-01 |
| REQ-TH-02 | Chạy với `TreeOptions.MaxKeys` = 3 hoặc 5 (t = 2 hoặc 3; page size vẫn ∈ {4096, 8192, 16384}) và buffer pool 8 frame để ép split, merge, evict, compaction xảy ra thường xuyên | Thống kê cho thấy `Splits`, `Merges`, `Evictions`, `Compactions` > 0 | T-TH-03 |
| REQ-TH-03 | Fuzz (`go test -fuzz`) giải mã đầu vào thành chuỗi thao tác; sau mỗi thao tác gọi `Check()` và so với model | Corpus lỗi được lưu trong `testdata/fuzz/` và chạy lại như test thường | T-TH-06 |
| REQ-TH-04 | Test đóng và mở lại file (`REQ-IDX-04`) | | T-TH-04 |
| REQ-TH-05 | Khi lệch, in seed, số thứ tự thao tác và chuỗi thao tác rút gọn tối thiểu để tái hiện | | T-TH-07 |

### 5.11 Inspector cấu trúc (`inspect`, `cmd/inspect`)

**Mục đích:** đọc file dữ liệu sau pha nạp để (1) kiểm tra cấu trúc đúng như thiết lập trước khi đo, (2) lấy số liệu cấu trúc cho RQ1, RQ3–RQ6 (số mức, độ đầy, độ liền kề, số page theo loại), (3) cung cấp dữ liệu cho màn hình “Cấu trúc trên đĩa” (`REQ-UI-07`) để học cách cấu trúc nằm trên đĩa.

**Nguyên tắc:** inspector là tiến trình riêng, không bao giờ chạy trong pha đo, và chỉ đọc file. Nó đọc thẳng qua pager, không qua buffer pool của lần chạy, nên không làm thay đổi bộ đếm I/O của lần đo. Việc đọc làm nóng page cache của hệ điều hành, nên sau inspect luôn phải xóa page cache (`REQ-INSP-07`).

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-INSP-01 | Mở file chỉ đọc; quét tuần tự page 0 … NumPages − 1; phân loại theo `page_type`; kiểm tra CRC32C và `page_id` của từng page; đếm page theo loại và đếm page free bằng cách đi chuỗi free list | Tổng số page các loại = NumPages; số page free khớp `meta.freelist_count`; file không đổi (so SHA-256 trước và sau) | T-INSP-01 |
| REQ-INSP-02 | Thống kê theo tầng. Cây: duyệt theo chiều rộng từ `root_page`, mỗi mức ghi số node, số khóa trung bình, độ đầy; số mức L so với cận ở mục 5.0 A3. Hash: số page directory, histogram local depth, kiểm tra Σ 2^(G − d) = 2^G. LSM: theo từng bảng và level, số page data, index, bloom và số bản ghi | Trên cây dựng tay với page 512 B, mọi số đếm khớp giá trị tính tay | T-INSP-02 |
| REQ-INSP-03 | Độ đầy và độ liền kề. Histogram 10 bin độ đầy của page dữ liệu (lá, bucket, `sst_data`) và độ đầy trung bình. Với cấu trúc có thứ tự: duyệt page dữ liệu theo thứ tự khóa, tính tỉ lệ cặp kế tiếp có page id liền nhau và trung bình \|Δ page id\| | Bulk-load 100.000 khóa cho độ liền kề ≥ 99%; insert ngẫu nhiên 100.000 khóa cho < 5% | T-INSP-03 |
| REQ-INSP-04 | `--page <id>`: giải mã một page: header, mảng slot, từng cell (key dạng hex, con hoặc tóm tắt value), số byte của header, slot, vùng trống, vùng cell; với meta, directory, bloom thì in theo cấu trúc riêng | Golden file JSON cho một page mỗi loại, dựng bằng page codec | T-INSP-04 |
| REQ-INSP-05 | `--trace-get <key> --cache warm\|cold`: mở index với buffer pool theo cấu hình của lần chạy, warm-up như `REQ-BENCH-06`, rồi gọi `Get` với hook ghi từng `Fetch`: page id, offset, hit hay miss, slot được chọn, số lần so sánh. Hook là trường hàm trong buffer pool, mặc định `nil`; runner benchmark không bao giờ gắn hook | B+tree: số bước = L; chế độ `cold`: misses = số page trên đường đi; benchmark với hook `nil` không đổi số đo so với bản không có hook (A/A, `REQ-ENV-09`) | T-INSP-05 |
| REQ-INSP-06 | Kiểm tra cấu trúc trước khi đo, ghi `structure_ok` và `structure_notes` vào `runs.csv`: checker của engine (`REQ-CHK-*`) sạch; số mức trong cận lý thuyết; độ đầy trong khoảng kỳ vọng của workload nạp (W2 ngẫu nhiên: 69 ± 3%; W1 với split 50/50: 50 ± 3%; bulk-load: mục tiêu ± 2%); `record_count` = N; `options_hash` khớp cấu hình; CRC đúng mọi page đang dùng; free list rỗng nếu pha nạp chỉ có insert. Mục chỉ cần ghi nhận (ví dụ L0 còn bảng, page free nhiều) ghi vào `structure_notes` mà không làm `structure_ok` sai | Mỗi kiểm tra có test với file cố ý sai tương ứng | T-INSP-06 |
| REQ-INSP-07 | Vị trí trong một lần chạy: sau load → Flush → Close, runner gọi `bin/inspect` thành tiến trình riêng, rồi **luôn** xóa page cache trước khi mở lại, kể cả khi `cache = warm` (warm-up của pha đo sẽ làm nóng lại). Thời gian inspect không tính vào kết quả. Tắt được bằng `inspect: false` trong cấu hình; mặc định bật | Log có pha `inspect` đúng thứ tự; số `pread` của pha đo không đổi khi bật hay tắt inspect (A/A) | T-INSP-07 |
| REQ-INSP-08 | Xuất `results/structure/<run_id>.json` theo mục 7.5; giao diện chỉ đọc file này, không mở file dữ liệu | Validate bằng JSON Schema | T-INSP-08 |

---

## 6. Benchmark

### 6.1 Workload (`bench/workload`)

| Mã | Workload | Pha load | Pha đo |
|---|---|---|---|
| W1 | Insert khóa tuần tự | Không | M insert khóa tăng dần, nối tiếp N khóa |
| W2 | Insert khóa ngẫu nhiên | Không | M insert khóa ngẫu nhiên chưa có |
| W3 | 100% đọc điểm (YCSB-C) | N bản ghi | M get |
| W4 | 95% đọc, 5% cập nhật (YCSB-B) | N bản ghi | M thao tác |
| W5 | 50% đọc, 50% cập nhật (YCSB-A) | N bản ghi | M thao tác |
| W6 | 95% quét ngắn, 5% insert (YCSB-E) | N bản ghi | M thao tác; độ dài quét đều trong [1, 100] |
| W7 | 50% insert, 50% delete | N bản ghi | M thao tác, xóa khóa đang tồn tại |

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-WL-01 | Sinh khóa tất định theo seed; khóa = số nguyên mã hóa big-endian, đệm tới `key_size` | Cùng seed cho cùng chuỗi byte | T-WL-01 |
| REQ-WL-02 | Phân phối uniform và Zipf (θ = 0,99, theo cách sinh của YCSB, có xáo trộn thứ hạng để khóa nóng không dồn một vùng) | Kiểm định chi bình phương trên 1 triệu mẫu khớp phân phối mong đợi | T-WL-02 |
| REQ-WL-03 | Tỉ lệ thao tác đúng như bảng (sai lệch ≤ 0,5% trên 1 triệu thao tác) | | T-WL-03 |
| REQ-WL-04 | Value ngẫu nhiên tất định theo seed, đúng `value_size` | | T-WL-04 |

### 6.2 Metric (`bench/metrics`)

| Metric | Định nghĩa | Nguồn |
|---|---|---|
| `page_fetches` | Số `Fetch` vào buffer pool (I/O logic) | PoolStats |
| `page_reads`, `page_writes` | Số lần đọc/ghi page thật qua pager (I/O vật lý) | IOStats |
| `fsyncs` | Số lần fsync | IOStats |
| `pool_hits`, `pool_misses`, `hit_rate` | hit / (hit + miss) | PoolStats |
| `bytes_user` | Σ(key + value) của Put + Σ key của Delete trong pha đo | Harness |
| `bytes_disk` | `BytesWritten` trong pha đo | IOStats |
| `write_amp` | bytes_disk / bytes_user | Tính |
| `read_amp` | page_reads / số thao tác đọc (Get, mỗi lần Scan tính 1) | Tính |
| `space_amp` | FileBytes / LiveBytes cuối pha đo | Stats |
| `ops_per_sec` | Số thao tác / thời gian pha đo | Harness |
| `p50_us`, `p99_us`, `p999_us` | Phân vị latency từng thao tác (HdrHistogram, 1 µs – 60 s, 3 chữ số có nghĩa) | Harness |
| `height`, `fill_factor`, `splits`, … | Từ `Stats()` sau pha load và cuối pha đo | Stats |

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-BENCH-01 | Chụp bộ đếm trước và sau pha đo, ghi hiệu | Chạy workload giả với số I/O biết trước cho đúng số | T-BENCH-01 |
| REQ-BENCH-02 | Chụp toàn bộ bộ đếm mỗi 1 giây trong pha đo vào `timeseries/<run_id>.csv`; ghi sự kiện của cấu trúc (split dây chuyền tới gốc, nhân đôi directory, compaction) kèm thời điểm | File có đúng số dòng ≈ thời gian chạy (giây) | T-BENCH-02 |
| REQ-BENCH-03 | Latency đo bằng `time.Now()` quanh từng thao tác, ghi vào histogram, không lưu từng giá trị | | T-BENCH-03 |
| REQ-BENCH-04 | Mỗi lần chạy ghi đúng một dòng vào `runs.csv` (mục 7.2), ghi nguyên tử (ghi file tạm rồi append) | Chạy song song 2 tiến trình không làm hỏng file | T-BENCH-04 |
| REQ-BENCH-05 | Kiểm tra hợp lý tự động sau mỗi lần chạy, ghi cột `sanity_ok` và `sanity_notes`: lookup cache lạnh của cây có `page_reads/op` ≤ chiều cao; `hits + misses == fetches` | | T-BENCH-05 |
| REQ-BENCH-06 | Pha của một lần chạy: load → Flush → Close → inspect (`REQ-INSP-07`, nếu bật) → (xóa page cache nếu `cache = cold`, hoặc nếu vừa inspect) → mở lại → (warm-up 10% M nếu `cache = warm`) → đo → Flush → ghi kết quả | Log có đủ các pha theo thứ tự | T-BENCH-06 |
| REQ-BENCH-07 | `Flush()` gọi mỗi `batch_ops` thao tác ghi và ở cuối pha đo (`DEC-06`) | `fsyncs` khớp số batch | T-BENCH-07 |

### 6.3 Runner và môi trường (`cmd/runall`)

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-ENV-01 | `expand`: sinh file cấu hình cho cả ma trận từ một file đặc tả đợt chạy (structures × options × workloads × distributions × reps); hỗ trợ “quét mọi phương án” cho giai đoạn tinh chỉnh | Đặc tả 4 × 7 × 2 × 5 sinh đúng 280 file, tên tất định | T-ENV-01 |
| REQ-ENV-02 | Chạy tuần tự, thứ tự trộn ngẫu nhiên theo seed của đợt | | T-ENV-02 |
| REQ-ENV-03 | Chạy tiếp được: bỏ qua lần chạy đã có trong `runs.csv`; lần lỗi được ghi log và đánh dấu, không dừng cả đợt | Giết runner giữa chừng rồi chạy lại: không chạy trùng | T-ENV-03 |
| REQ-ENV-04 | Mỗi lần chạy là một tiến trình `bin/bench` riêng; runner chờ tiến trình kết thúc, không dò trạng thái liên tục | | T-ENV-04 |
| REQ-ENV-05 | Áp cấu hình `env`: ghim CPU bằng `taskset`, đặt `GOMAXPROCS`, `GOGC`, `GOMEMLIMIT`, giới hạn RAM qua cgroup (nếu có quyền), thư mục log | Kiểm tra bằng `/proc/<pid>/status` trong test tích hợp | T-ENV-05 |
| REQ-ENV-06 | Xóa page cache trước mỗi lần đo lạnh (`sync; echo 3 > /proc/sys/vm/drop_caches`); không có quyền thì dừng đợt chạy với thông báo rõ | | T-ENV-06 |
| REQ-ENV-07 | Preflight trước mỗi đợt, ghi vào `results/preflight.json`: CPU governor = performance; turbo tắt; ổ đo còn ≥ 50 GB; có quyền xóa page cache; không có tiến trình dùng > 5% CPU ngoài runner; giao diện không chạy trên máy đo. Mục chưa đạt thì cảnh báo, cho phép chạy khi có cờ `--force` và ghi lại | | T-ENV-07 |
| REQ-ENV-08 | Ghi `results/env.json` một lần mỗi đợt: CPU, RAM, model SSD, kernel, file system, phiên bản Go, git SHA, kết quả `fio` cơ bản (đọc ngẫu nhiên 4 KB, fsync) | | T-ENV-08 |
| REQ-ENV-09 | Thử nghiệm A/A tuỳ chọn trước đợt chính: một cấu hình chạy 5 lần khi giao diện bật và 5 lần khi tắt; chênh lệch throughput median vượt độ lệch giữa các lần lặp thì cảnh báo | | T-ENV-09 |
| REQ-ENV-10 | Log và chuỗi thời gian ghi vào thư mục cấu hình (mặc định `/dev/shm/bench`), không ghi lên ổ dữ liệu đo; sao chép về `results/` sau mỗi lần chạy | | T-ENV-10 |

### 6.4 Quy trình hai giai đoạn và tiêu chí chọn

1. **Giai đoạn 1 (tinh chỉnh):** với mỗi cấu trúc × workload × phân phối, chạy mọi phương án trong không gian tinh chỉnh (bảng dưới) với **seed thử**, 3 lần; N = 1 triệu. Kiểm lại phương án thắng ở N = 10 triệu.
2. **Chọn bản tốt nhất** (`analysis/select_best.py`), tiêu chí đặt trước: median `page_reads + page_writes` mỗi thao tác nhỏ nhất; nếu chênh dưới 5% thì chọn throughput cao hơn. Ghi `results/best_configs.json`.
3. **Giai đoạn 2 (so sánh):** chạy bản tốt nhất của 4 cấu trúc trên 7 workload × 2 phân phối với **seed mới**, 5 lần, N = 10 triệu (280 lần chạy).
4. **So sánh phụ:** chạy bản mặc định của 4 cấu trúc trên cùng ma trận.

| Cấu trúc | Không gian tinh chỉnh |
|---|---|
| B-tree | 6 khía cạnh `TreeOptions` + nạp dữ liệu (insert / bulk-load), đổi từng khía cạnh một quanh phương án mặc định |
| B+tree | Như B-tree |
| Extendible hash | `OnFull` × `BucketPages` |
| LSM-tree | `Compaction` × `BloomBitsKey` × `MemtableBytes` |

Ma trận bổ sung cho từng RQ:

| RQ | Biến thay đổi | Cấu trúc |
|---|---|---|
| RQ1 | page size (4 / 8 / 16 KB) × value size (16 / 100 / 500 B) × thứ tự insert (tuần tự, ngẫu nhiên) | B-tree |
| RQ3 | value size × độ dài scan (10 / 100 / 10.000) | B-tree, B+tree tốt nhất |
| RQ4 | buffer pool 1%, 5%, 10%, 50%, 100% dữ liệu trên W3 | B-tree, hash tốt nhất |
| RQ5 | thứ tự khóa trên W1, W2, W5 | B-tree, LSM tốt nhất |

Cấu hình chuẩn khi không thay đổi: page 4 KB, key 16 B, value 100 B, N = 10 triệu, M = 1 triệu, buffer pool 5% dữ liệu, `batch_ops` = 1000, cache lạnh.

### 6.5 Phân tích (`analysis/`)

| ID | Yêu cầu | Tiêu chí chấp nhận | Test |
|---|---|---|---|
| REQ-ANA-01 | Gom `runs.csv` theo cấu hình (bỏ `rep`), tính median và khoảng tin cậy 95% (bootstrap 10.000 lần lấy mẫu lại, seed cố định) | Dữ liệu tổng hợp có kết quả biết trước cho đúng | T-ANA-01 |
| REQ-ANA-02 | `select_best.py` áp đúng tiêu chí ở 6.4 | Bộ dữ liệu giả có đáp án biết trước | T-ANA-02 |
| REQ-ANA-03 | Bảng cấu trúc × workload: tỉ lệ so với B-tree tốt nhất cho từng metric, kèm giá trị tuyệt đối; hash ở W6 ghi “không hỗ trợ” | | T-ANA-03 |
| REQ-ANA-04 | Biểu đồ: page read mỗi lookup theo N với đường bậc thang lý thuyết; fill factor dự đoán so với đo; heatmap tỉ lệ; cột có khoảng tin cậy; tam giác RUM | Sinh đủ file hình từ dữ liệu mẫu | T-ANA-04 |
| REQ-ANA-05 | Lần chạy có `sanity_ok = false` hoặc nằm trong `excluded.csv` bị loại, kèm lý do trong báo cáo phân tích | | T-ANA-05 |
| REQ-ANA-06 | Hàm tính lý thuyết (`theory.py`): K, t, chiều cao dự đoán theo công thức 5.5, 5.6 | Trùng với `REQ-PAGE-05` | T-ANA-06 |

---

## 7. Hợp đồng dữ liệu

### 7.1 File cấu hình một lần chạy (`runs/<run_id>.json`)

```json
{
  "run_id": "r-0142",
  "batch_id": "b-2026-12-20-compare",
  "phase": "compare",
  "engine": "lsm",
  "options": { "compaction": "leveling", "bloom_bits_per_key": 10, "memtable_bytes": 8388608, "l0_trigger": 4, "tiering_runs": 4 },
  "storage": { "page_size": 4096, "pool_frames": 14200, "fsync": "batch", "batch_ops": 1000, "direct_io": false },
  "data": { "key_size": 16, "value_size": 100, "n_records": 10000000 },
  "workload": { "id": "W5", "distribution": "zipf", "theta": 0.99, "ops": 1000000, "scan_max": 100, "seed": 20261205 },
  "cache": "cold",
  "rep": 3,
  "env": { "host": "benchmark-01", "cpus": "2-5", "gomaxprocs": 4, "gogc": 400, "gomemlimit": "4GiB", "mem_limit": "8GB", "drop_caches": true, "log_dir": "/dev/shm/bench" }
}
```

| Trường | Giá trị hợp lệ |
|---|---|
| `engine` | `btree`, `bplustree`, `exthash`, `lsm` |
| `options` của `btree`, `bplustree` | `split_timing`: `on_overflow` \| `preemptive`; `split_ratio`: `even_50_50` \| `skewed_90_10`; `overflow`: `split_now` \| `redistribute_first`; `delete`: `fix_underflow` \| `preemptive` \| `lazy`; `node_search`: `binary` \| `linear`; `load`: `insert` \| `bulk`; `bulk_fill`: 0,5–1,0 |
| `options` của `exthash` | `on_full`: `split_now` \| `one_overflow_page`; `bucket_pages`: 1 \| 2 |
| `options` của `lsm` | `compaction`: `leveling` \| `tiering`; `bloom_bits_per_key`: 0 \| 5 \| 10; `memtable_bytes` > 0 |
| `storage.page_size` | 4096 \| 8192 \| 16384 |
| `workload.id` | `W1` … `W7` |
| `workload.distribution` | `uniform` \| `zipf` |
| `cache` | `cold` \| `warm` |

`REQ-CFG-01`: cấu hình sai (trường thiếu, giá trị ngoài danh sách, tổ hợp vô nghĩa như `scan` cho hash) bị từ chối trước khi chạy, thông báo chỉ rõ trường. Test: `T-CFG-01`.
`REQ-CFG-02`: `options_hash` (SHA-256 của `options` đã chuẩn hóa) ghi vào meta page và `runs.csv`. Test: `T-CFG-02`.

### 7.2 `results/runs.csv`

Một dòng mỗi lần chạy:

```
run_id, batch_id, phase, git_sha, engine, options_hash, options_json,
workload, distribution, n_records, key_size, value_size, page_size, pool_frames,
batch_ops, cache, rep, seed,
ops, secs, ops_per_sec, p50_us, p99_us, p999_us,
page_fetches, page_reads, page_writes, fsyncs, pool_hits, pool_misses, hit_rate,
bytes_user, bytes_disk, write_amp, read_amp, space_amp, file_bytes, live_bytes,
height, min_degree_t, fill_factor, splits, merges, borrows, redistributions,
dir_doublings, bucket_splits, flushes, compactions, compacted_bytes,
gc_cycles, gc_pause_total_ms, sanity_ok, sanity_notes, structure_ok, structure_notes,
leaf_contiguity, started_at, finished_at
```

### 7.3 `results/timeseries/<run_id>.csv`

```
t_sec, ops_done, ops_per_sec_interval, page_reads, page_writes, fsyncs,
pool_hits, pool_misses, p99_us_interval, event
```

`event` rỗng hoặc một trong: `split_to_root`, `dir_doubling`, `memtable_flush`, `compaction_start`, `compaction_end`.

### 7.4 `results/best_configs.json`

```json
{ "btree": { "W1": { "zipf": { "options": { "split_ratio": "skewed_90_10" }, "metric": 1.21, "runner_up": "even_50_50", "gap_pct": 38.0 } } } }
```

### 7.5 `results/structure/<run_id>.json` (`REQ-INSP-08`)

```json
{
  "run_id": "r-0141", "engine": "btree", "snapshot": "after_load",
  "file_bytes": 1912967168, "num_pages": 467033, "live_bytes": 1160000000,
  "pages_by_type": { "meta": 1, "btree_node_internal": 20852, "btree_node_leaf": 446180, "free": 0 },
  "height": 6, "height_bounds": [5, 6],
  "levels": [ { "level": 1, "pages": 1, "avg_keys": 1.0, "fill": 0.03 }, { "level": 6, "pages": 446180, "avg_keys": 21.4, "fill": 0.691 } ],
  "fill_hist": [0, 0, 0, 0, 0.080, 0.240, 0.215, 0.180, 0.155, 0.130],
  "contiguity": { "adjacent_ratio": 0.004, "mean_gap_pages": 148700 },
  "page_map": "base64: 2 byte mỗi page = 4 bit page_type + 7 bit độ đầy (%)",
  "checks": [ { "id": "height_in_bounds", "ok": true, "note": "" } ],
  "structure_ok": true
}
```

`levels` của hash là directory và các nhóm local depth; của LSM là memtable, từng bảng L0, L1 và page free. `page_map` cho phép giao diện vẽ bất kỳ cửa sổ page nào mà không mở file dữ liệu (467.033 page × 2 B ≈ 0,9 MB).

---

## 8. Yêu cầu phi chức năng

| ID | Yêu cầu |
|---|---|
| NFR-01 | **Tất định:** cùng cấu hình và seed cho cùng chuỗi thao tác và cùng bộ đếm page I/O (độ lệch 0) trên mọi máy |
| NFR-02 | **Tái lập:** mọi kết quả truy được về git SHA, file cấu hình, `env.json`; không sửa tay file trong `results/` |
| NFR-03 | **Không đổi code khi benchmark:** mọi thay đổi giữa các lần chạy chỉ qua file cấu hình (`DEC-01`) |
| NFR-04 | **Đường nóng không cấp phát:** `Get` trúng cache và `Fetch` hit không cấp phát bộ nhớ heap (`testing.AllocsPerRun`) |
| NFR-05 | **Ghi nhận GC:** mỗi lần chạy ghi số chu kỳ GC và tổng thời gian dừng (`runtime/metrics`) |
| NFR-06 | **Build:** benchmark chỉ dùng bản build không có `-race`, không bật build tag `debug` |
| NFR-07 | **Chất lượng mã:** `gofmt`, `go vet` sạch; CI chạy `go test ./...`, `go test -race ./...`, fuzz 60 giây mỗi engine cho mỗi pull request |
| NFR-08 | **Thời lượng:** giai đoạn so sánh (280 lần chạy) hoàn tất trong ≤ 24 giờ trên máy đo; nếu vượt, giảm M trước khi giảm N |
| NFR-09 | **Giao diện không gây nhiễu:** giao diện chỉ đọc `results/`, không chạy trên máy đo khi đo chính thức |

---

## 9. Chiến lược test (TDD)

### 9.1 Các tầng test

| Tầng | Công cụ | Phạm vi | Khi nào chạy |
|---|---|---|---|
| Unit | `testing` | Pager, page codec, buffer pool, từng thao tác của cấu trúc trên cây nhỏ | Mọi lần commit |
| Kịch bản định trước | `testing`, cây t = 2, 3 | Từng trường hợp split, borrow, merge, nhân đôi directory, compaction | Mọi lần commit |
| Property / differential | `testing` + `internal/testutil` | Mỗi engine × mỗi tổ hợp Options so với model | Mọi lần commit (10.000 thao tác); đêm (1 triệu) |
| Fuzz | `go test -fuzz` | Chuỗi thao tác giải mã từ byte | CI 60 giây; trước đóng băng 1 giờ mỗi engine |
| Invariant | `check.*` sau mỗi thao tác (build tag `debug`) | Mọi test ở trên | Cùng các test trên |
| Tích hợp benchmark | `cmd/bench` với N = 10.000 | Một lần chạy đầy đủ các pha, xuất CSV đúng định dạng | Mọi pull request chạm `bench/` |
| Phân tích | `pytest` | Hàm thống kê, chọn bản tốt nhất, lý thuyết | Mọi pull request chạm `analysis/` |
| Môi trường | Script trên máy đo | Preflight, A/A | Trước mỗi đợt chạy |

### 9.2 Danh mục test chính

| Test | Kiểm chứng | Mô tả ngắn |
|---|---|---|
| T-PAGER-01..08 | REQ-PAGER-01..06 | Round-trip, page 0, free list bền, đếm I/O, đọc ngoài phạm vi, O_DIRECT |
| T-PAGE-01..07 | REQ-PAGE-01..06 | Round-trip header/cell, chèn/xóa slot, đầy page, checksum, công thức sức chứa, meta page |
| T-BP-01..06 | REQ-BP-01..06 | Không cấp phát khi hit, Clock định trước, không evict frame pin, write-back dirty, thống kê, phát hiện dùng sau unpin |
| T-IDX-01..03 | REQ-IDX-03, 05, 06 | Sai kích thước, `Open` theo engine, Get trả bản sao |
| T-BT-01..07 | REQ-BT-01..07 | Search dừng sớm, ghi đè, 5 trường hợp delete, scan, cận chiều cao, đếm split/merge, bulk-load |
| T-BT-10..15 | REQ-BT-10..15 | Mỗi phương án Options |
| T-BPT-01..06 | REQ-BPT-01..06 | Lookup tới lá, split lá/node trong, scan theo chuỗi lá, Options, bulk-load, chuỗi lá sau merge |
| T-HASH-01..05 | REQ-HASH-01..05 | Ngữ nghĩa, nhân đôi directory, overflow page, không thu nhỏ, tất định |
| T-LSM-01..09 | REQ-LSM-01..09 | Thứ tự đọc, skip list, WAL, Bloom, leveling, tiering, sự kiện compaction, scan trộn, thu hồi page |
| T-CHK-01..05 | REQ-CHK-01..05 | Checker đúng và bắt được cây hỏng cố ý |
| T-INSP-01..08 | REQ-INSP-01..08 | Quét và phân loại page, thống kê tầng, độ đầy và liền kề, dump page (golden), trace lookup, kiểm tra trước đo với file cố ý sai, vị trí trong pha chạy, schema JSON |
| T-TH-01..07 | REQ-TH-*, REQ-IDX-01, 02, 04 | Differential, scan, page nhỏ, mở lại file, ma trận Options, fuzz, rút gọn chuỗi lỗi |
| T-WL-01..04 | REQ-WL-01..04 | Tất định, phân phối, tỉ lệ thao tác, value |
| T-BENCH-01..07 | REQ-BENCH-01..07 | Bộ đếm, chuỗi thời gian, histogram, ghi CSV nguyên tử, kiểm tra hợp lý, thứ tự pha, số fsync |
| T-ENV-01..10 | REQ-ENV-01..10 | Sinh ma trận, trộn thứ tự, chạy tiếp, tiến trình riêng, áp env, xóa page cache, preflight, env.json, A/A, thư mục log |
| T-CFG-01..02 | REQ-CFG-01..02 | Kiểm tra cấu hình, options_hash |
| T-ANA-01..06 | REQ-ANA-01..06 | Median và CI, chọn bản tốt nhất, bảng tỉ lệ, biểu đồ, loại lần chạy lỗi, lý thuyết |

### 9.3 Mẫu test (ví dụ để viết trước khi code)

```go
// T-BP-03: không bao giờ evict frame đang pin (REQ-BP-03)
func TestPool_NoEvictPinned(t *testing.T) {
    p := newTestPool(t, 3 /*frames*/)
    f1 := mustNew(t, p); f2 := mustNew(t, p); f3 := mustNew(t, p)
    _ = []*bufferpool.Frame{f1, f2, f3} // giữ cả ba ở trạng thái pin
    if _, err := p.NewPage(); !errors.Is(err, bufferpool.ErrNoFreeFrame) {
        t.Fatalf("want ErrNoFreeFrame, got %v", err)
    }
}

// T-TH-01: differential với model (REQ-TH-01)
func TestDifferential(t *testing.T) {
    for _, cfg := range testutil.AllEngineConfigs(t, testutil.SmallPages) {
        t.Run(cfg.Name(), func(t *testing.T) {
            idx := testutil.Open(t, cfg)
            model := testutil.NewModel()
            for i, op := range testutil.RandomOps(seed, 10_000, cfg) {
                got, want := testutil.Apply(idx, op), testutil.Apply(model, op)
                if !got.Equal(want) {
                    t.Fatalf("op %d %v: got %v want %v (seed %d)", i, op, got, want, seed)
                }
                if err := idx.Check(); err != nil { t.Fatalf("op %d: %v", i, err) }
            }
        })
    }
}

// T-TH-06: fuzz chuỗi thao tác (REQ-TH-03)
func FuzzBTreeOps(f *testing.F) {
    f.Add([]byte{0x01, 0x02, 0x03})
    f.Fuzz(func(t *testing.T, data []byte) {
        idx := testutil.Open(t, testutil.BTreeSmall())
        model := testutil.NewModel()
        for _, op := range testutil.DecodeOps(data) {
            testutil.MustMatch(t, testutil.Apply(idx, op), testutil.Apply(model, op))
            testutil.MustCheck(t, idx)
        }
    })
}
```

---

## 10. Kế hoạch triển khai theo REQ

| Tuần | Pha | REQ cần xong | Người |
|---|---|---|---|
| 1–2 | Nền chung | REQ-PAGER-*, REQ-PAGE-*, REQ-BP-*, REQ-IDX-*, REQ-TH-01..05 (với một index giả dùng `map`), REQ-CFG-*, REQ-WL-*, REQ-BENCH-01..04 | A: page, IDX · B: pager, BP · D: TH, CFG, WL, BENCH · C: tổng quan tài liệu · Trưởng nhóm: đề cương |
| 3–5 | Cài đặt | REQ-BT-01..07, REQ-BT-10..16, REQ-BPT-*, REQ-HASH-*, REQ-LSM-*, REQ-CHK-*, REQ-INSP-01..04, REQ-ANA-06 | A: BT · B: BPT · C: HASH · D: LSM · Trưởng nhóm: lý thuyết, CHK cho cây, INSP-01..04 (dùng luôn để gỡ lỗi khi cài đặt) |
| 6 | Đóng băng | REQ-BENCH-05..07, REQ-ENV-*, REQ-INSP-05..08, fuzz 1 giờ mọi engine, pilot | Cả nhóm |
| 7 | Giai đoạn 1 | REQ-ANA-01, 02; chạy tinh chỉnh; `best_configs.json` | Cả nhóm |
| 8 | Giai đoạn 2 | REQ-ANA-03..05; chạy so sánh và ma trận bổ sung | Cả nhóm |
| 9 | Hoàn thiện | Báo cáo, slide, đóng gói | Cả nhóm |
| Mở rộng | — | REQ-UI-*, Bε-tree, `/metrics` | Ai rảnh trước |

**Thứ tự cắt khi trễ:** Bε-tree → compaction nhiều level của LSM → baseline SQLite/LMDB/RocksDB → phương án phụ của RQ2 (dồn sang node anh em, tìm tuyến tính) → thu hẹp tinh chỉnh hash và LSM còn một khía cạnh mỗi cấu trúc → extendible hash. **Không cắt:** RQ1, RQ2, RQ3 và toàn bộ test tính đúng đắn.

---

## 11. Giao diện benchmark (mở rộng)

Công nghệ: Streamlit (Python), đọc `results/` và `runs/`; chạy trên máy khác máy đo (`NFR-09`). Mockup: 5 màn hình.

| ID | Màn hình | Yêu cầu |
|---|---|---|
| REQ-UI-01 | Thiết lập | Chọn cấu trúc, workload, phân phối, N, page size, buffer pool, số lần lặp, giai đoạn; nhóm “Cấu hình engine” với `TreeOptions`, `HashOptions`, `LSMOptions`, nền chung, mỗi ô có “quét mọi phương án”; nhóm “Môi trường” với chế độ triển khai, CPU, bộ nhớ và Go runtime, đĩa và log, tần suất làm mới; hiển thị số lần chạy và thời gian ước tính; xuất đặc tả đợt chạy cho `REQ-ENV-01`; xem trước file cấu hình |
| REQ-UI-02 | Hàng đợi | Danh sách lần chạy với trạng thái chờ / đang chạy / xong / lỗi, mở log; kết quả preflight |
| REQ-UI-03 | Theo dõi trực tiếp | Đọc dòng cuối `timeseries/<run_id>.csv` mỗi 5 giây (tắt được); 4 chỉ số; biểu đồ throughput và page I/O theo giây, vùng sự kiện |
| REQ-UI-04 | So sánh cấu trúc | Heatmap cấu trúc × workload theo metric chọn, chế độ tốt nhất / mặc định; cột có khoảng tin cậy; bảng phương án B-tree thắng (RQ2) |
| REQ-UI-05 | Lý thuyết và RUM | Page read theo N với đường lý thuyết; bảng dự đoán so với đo; tam giác RUM; bảng ba hệ số khuếch đại |
| REQ-UI-07 | Cấu trúc trên đĩa | Đọc `results/structure/<run_id>.json` (`REQ-INSP-08`): thẻ thống kê; tổ chức theo tầng; công thức áp dụng với số thay vào; bản đồ 256 page liên tiếp từ `page_map` (màu theo loại, tô theo độ đầy); histogram độ đầy kèm ngưỡng tối thiểu; bảng lần theo lookup và nội dung byte của page lấy từ kết quả `--trace-get` và `--page` đã lưu sẵn; danh sách kiểm tra trước đo |
| REQ-UI-06 | Mọi màn hình | Chỉ đọc kết quả; dùng lại hàm của `analysis/`; ghi rõ khi đang hiển thị dữ liệu mẫu |

---

## 12. Câu hỏi mở

| ID | Câu hỏi | Ảnh hưởng | Đề xuất |
|---|---|---|---|
| OQ-01 | Split lệch 90/10 vi phạm bất biến “mọi node trừ gốc có ≥ t − 1 khóa” của B-tree cổ điển. Chấp nhận nới lỏng cho node ngoài cùng bên phải (như PostgreSQL làm với B+tree), hay chỉ áp dụng cho B+tree? | REQ-BT-11, REQ-CHK-01, lập luận về cận chiều cao | Nới lỏng có kiểm soát, ghi rõ trong báo cáo rằng cận chiều cao chỉ còn đúng gần đúng với phương án này |
| OQ-02 | Lazy delete làm mất cận chiều cao lý thuyết. Có giữ phương án này trong RQ2 không? | REQ-BT-14 | Giữ, vì nó minh họa đánh đổi tốc độ xóa và fill; báo cáo rõ |
| OQ-03 | Thông số máy đo (CPU, RAM, SSD) | REQ-ENV-08, NFR-08 | Chốt trước tuần 6 |
| OQ-04 | Thầy có yêu cầu thêm YCSB-D (đọc bản mới nhất) và YCSB-F (đọc-sửa-ghi) không? | 6.1, số lần chạy tăng khoảng 30% | Hỏi trong buổi trình bày |
| OQ-05 | Có cần O_DIRECT cho kết quả chính hay chỉ dùng xóa page cache? | REQ-PAGER-06 | Mặc định xóa page cache; O_DIRECT làm thí nghiệm phụ nếu còn thời gian |
| OQ-06 | Hạn nộp, tiêu chí chấm, thời lượng bảo vệ | Mục 10 | Hỏi thầy |
| OQ-07 | LSM: L1 có khoảng 1.855 page index (N = 10⁷). Tìm page index nào chứa khóa bằng cách nào? Nếu tìm nhị phân trên chính các page index thì mỗi lookup tốn thêm tới ⌈log₂ 1.855⌉ = 11 lần `Fetch` | REQ-LSM-01, page_reads/op của RQ4, RQ5 | Khi mở bảng, nạp khóa đầu của mỗi page index (fence key) vào RAM: 1.855 × 24 B ≈ 44 KB, tính vào bộ nhớ chứ không vào I/O, giống LevelDB và RocksDB giữ index block trong bộ nhớ. Ghi rõ trong báo cáo vì cây không được ưu đãi tương tự (node trong của cây vẫn đi qua buffer pool) |
| OQ-08 | Lá B-tree dùng cùng định dạng cell với node trong nên 8 B con luôn bằng 0, lãng phí 8/124 ≈ 6% mỗi cell. Có thêm định dạng lá gọn (key + value, 34 khóa/lá thay vì 31) không? | REQ-BT-*, RQ2, REQ-CHK-01 (t của lá khác t của node trong) | Giữ định dạng chung làm bản cài đặt mặc định, đúng giáo trình; thêm `LeafCell: Compact` làm phương án RQ2 nếu còn thời gian, xếp trong thứ tự cắt cùng nhóm “phương án phụ của RQ2” |

---

## 13. Tài liệu tham khảo

- Bayer, McCreight. Organization and maintenance of large ordered indexes. Acta Informatica 1(3), 1972.
- Comer. The ubiquitous B-tree. ACM Computing Surveys 11(2), 1979.
- Cormen, Leiserson, Rivest, Stein. Introduction to Algorithms, chương B-tree.
- Graefe. Modern B-tree techniques. Foundations and Trends in Databases 3(4), 2011.
- Johnson, Shasha. B-trees with inserts and deletes: why free-at-empty is better than merge-at-half. JCSS 47(1), 1993.
- Fagin, Nievergelt, Pippenger, Strong. Extendible hashing. ACM TODS 4(3), 1979.
- O’Neil, Cheng, Gawlick, O’Neil. The log-structured merge-tree. Acta Informatica 33(4), 1996.
- Athanassoulis và cộng sự. Designing access methods: the RUM conjecture. EDBT 2016.
- Aggarwal, Vitter. The input/output complexity of sorting and related problems. CACM 31(9), 1988.
- Cooper và cộng sự. Benchmarking cloud serving systems with YCSB. SoCC 2010.
- Raasveldt và cộng sự. Fair benchmarking considered difficult. DBTest 2018.
- Petrov. Database Internals. O’Reilly, 2019.

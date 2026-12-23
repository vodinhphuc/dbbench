# B-tree trên đĩa: cài đặt, đo đạc và so sánh với lý thuyết

<p class="center"><b>Báo cáo đồ án môn Cấu trúc dữ liệu và Giải thuật</b><br>
Dự án <code>dbbench</code>, giai đoạn 1: RQ1 và RQ2 · Mã nguồn: <code>github.com/vodinhphuc/dbbench</code></p>

[TOC]

## I. Bài toán

### 1. Bối cảnh và động lực

Khi xây dựng một hệ thống thật, ta phải chọn cách cơ sở dữ liệu lưu và tìm dữ liệu trên đĩa: B-tree,
B+tree, bảng băm hay LSM-tree. Mỗi cấu trúc mạnh ở một kiểu tải và yếu ở kiểu khác. Sách giáo khoa cho
ta độ phức tạp tiệm cận, nhưng lựa chọn thực tế còn phụ thuộc kích thước page, kích thước khóa và giá
trị, thứ tự khóa được chèn, tỉ lệ đọc/ghi và độ "nóng" của khóa.

Mục tiêu dài hạn của dự án là **một hệ thống đo** các cấu trúc dữ liệu dùng trong cơ sở dữ liệu, để
hiểu điểm mạnh và yếu của từng cấu trúc, rồi dựa vào tính chất của dữ liệu và workload mà chọn cấu
hình cho dự án thật. Báo cáo này là **giai đoạn 1**: B-tree trên đĩa, đúng như bài giảng (Lecture 6 =
CLRS chương 18). Các giai đoạn sau (B+tree, hash, LSM: RQ3 đến RQ6) dùng lại cùng nền lưu trữ và bộ đo
(mục IV).

### 2. Phát biểu bài toán

Hai câu hỏi nghiên cứu:

- **RQ1.** Một B-tree cài trên đĩa thật (page cố định, buffer pool có giới hạn) có hành xử đúng như lý
  thuyết không? Cụ thể: chiều cao so với định lý h ≤ log_t((n+1)/2), số page phải đọc cho một lần tìm,
  độ đầy của node và số lần tách node trên mỗi lần chèn.
- **RQ2.** Các **biến thể cài đặt** của cùng một B-tree (lúc tách node, tỉ lệ tách, chia lại trước khi
  tách, ba chiến lược xóa, tìm trong node) khác nhau thế nào theo workload, và nên chọn biến thể nào?

**Input** của một lần đo:

| Nhóm | Tham số |
|---|---|
| Cấu hình chỉ mục | page size P ∈ {4096, 8192, 16384} B, key size k, value size v, `TreeOptions` (6 lựa chọn, mục II.4) |
| Dữ liệu | N bản ghi được nạp trước, thứ tự nạp (tăng dần hoặc ngẫu nhiên) |
| Workload | W1 đến W7 (bảng dưới), M thao tác được đo, phân phối khóa uniform hoặc Zipf (θ = 0,99) |
| Môi trường | buffer pool = 5% số page dữ liệu, `Flush` (fsync) sau mỗi 1000 thao tác ghi |

| Mã | Workload | Mã | Workload |
|---|---|---|---|
| W1 | chèn khóa tăng dần | W5 | 50% đọc, 50% cập nhật (YCSB-A) |
| W2 | chèn khóa ngẫu nhiên | W6 | 95% quét ngắn, 5% chèn (YCSB-E) |
| W3 | 100% đọc theo khóa (YCSB-C) | W7 | 50% chèn, 50% xóa khóa đang có |
| W4 | 95% đọc, 5% cập nhật (YCSB-B) | | |

**Output:** một dòng CSV mỗi lần chạy với các chi phí đo được: số page đọc và ghi trên đĩa mỗi thao
tác, số lần truy cập page qua buffer pool, chiều cao L, độ đầy, số lần tách/gộp/mượn, throughput và
latency p50/p99. Từ đó ta có các biểu đồ **so với lý thuyết** (RQ1), **so giữa các cấu hình** (RQ2), và
một **bảng quyết định**: tính chất workload → biến thể nên dùng.

### 3. Giả định

- Khóa và giá trị có **kích thước cố định** trong một file (mặc định key 16 B, value 100 B). Nhờ vậy số
  khóa tối đa của một node là một hằng số K, đúng như mô hình lý thuyết.
- Khóa so sánh theo byte (`bytes.Compare`); khóa số nguyên được mã hóa big-endian để thứ tự byte trùng
  thứ tự số.
- Một luồng ghi, không khóa (lock). Dữ liệu chỉ bền vững sau `Flush`; không có WAL hay phục hồi sau
  sự cố (crash). Đây là phạm vi của đồ án, không phải của một DBMS hoàn chỉnh.
- Đơn vị chi phí là **page I/O**: mỗi lần đọc hoặc ghi một page qua `pread`/`pwrite`.

### 4. Ràng buộc và điều kiện

- **Dữ liệu:** N từ 10⁴ đến 10⁷ bản ghi; key 8 đến 64 B; value 16 đến 500 B. File lớn nhất khoảng
  {{FILE_MAX}} (N = 10⁷, page 16 KB).
- **Thời gian:** mỗi lần chạy vài giây tới khoảng một phút; toàn bộ ma trận RQ1 + RQ2 ({{RUNS_TOTAL}} lần
  chạy) xong trong {{RUN_TIME}} trên máy đo.
- **Bộ nhớ:** buffer pool chỉ bằng **5% số page dữ liệu**, nên cây không bao giờ nằm gọn trong RAM
  "một cách tình cờ": mọi lần đọc page không có trong pool đều thành một lần đọc đĩa và được đếm.
- **Điều kiện thực tế:** trong dự án thật, cơ sở dữ liệu chạy trên rất nhiều loại hạ tầng (máy ảo
  cloud, đĩa ảo qua mạng, NVMe cục bộ), mỗi loại có độ trễ khác nhau gấp nhiều lần. Vì vậy **môi trường
  không phải biến của nghiên cứu**: kết luận chính dựa trên **số page I/O**, là con số chỉ phụ thuộc
  thuật toán và cấu hình, mang sang máy khác vẫn đúng. Thời gian chỉ là số liệu phụ, luôn ghi kèm môi
  trường. Máy đo là một ví dụ thực tế của kiểu "máy ảo": WSL2 (kernel 6.18) trên Windows, ext4 nằm
  trong đĩa ảo VHDX, 20 CPU dùng chung với Windows, 31 GiB RAM. Lớp cache của hệ điều hành không xóa
  được (cần quyền root), nên latency có thể tốt hơn thực tế; số page đọc thì không bị ảnh hưởng vì ta
  đếm ngay tại lệnh `pread`.

### 5. Ví dụ input và output

Input: cây của bài giảng (slide 30), t = 3 (mỗi node 2 đến 5 khóa), lần lượt chèn B, Q, L, F rồi xóa
F, M, G, D, B. Output do chương trình in ra (lệnh `tree` của REPL; `pN` là số page trên đĩa):

```
ban đầu    L1  p2[G M P X]
           L2  p3[A C D E] p4[J K] p5[N O] p6[R S T U V] p7[Y Z]
chèn Q     L1  p2[G M P T X]                         ← lá R S T U V đầy, tách trước khi xuống, T lên cha
chèn L     L1  p8[P]                                 ← gốc đầy: tách gốc, chiều cao 2 → 3
           L2  p2[G M] p9[T X]
chèn F     L1  p8[P]
           L2  p2[C G M] p9[T X]
           L3  p3[A B] p10[D E F] p4[J K L] p5[N O] p6[Q R S] p1[U V] p7[Y Z]
xóa F, M, G, D, B (các trường hợp 1, 2a, 2c, 3b, 3a)
           L1  p2[E L P T X]                         ← gốc rỗng sau 3b, chiều cao 3 → 2
           L2  p3[A C] p10[J K] p5[N O] p6[Q R S] p1[U V] p7[Y Z]
```

Mỗi bước khớp đúng hình trên slide 30 đến 33 và 45 đến 49 (được kiểm tự động trong
`btree/lecture_test.go`). Kèm theo mỗi lệnh, chương trình in chi phí, ví dụ lần tách khi chèn Q:
`page fetches 5 · disk reads 1, writes 0`. Lần đọc đĩa duy nhất đó là để lấy page 1 từ danh sách
page trống (free list) cho node mới, nên `p1[U V]` xuất hiện ở hình cuối.

## II. Giải pháp

### 1. Lý thuyết B-tree (CLRS 18, Lecture 6)

Một B-tree bậc tối thiểu **t ≥ 2** là cây tìm kiếm nhiều nhánh thỏa 5 tính chất:

1. Mỗi node x lưu n[x] khóa **tăng dần**; mọi khóa trong cây con thứ i nằm giữa khóa thứ i−1 và thứ i
   của x (tính chất cây tìm kiếm).
2. Mỗi node trừ gốc có **ít nhất t − 1** khóa; mọi node có **nhiều nhất 2t − 1** khóa (node "đầy").
3. **Mọi lá có cùng độ sâu** (bằng chiều cao h).
4. Node trong có n[x] khóa thì có đúng n[x] + 1 con; lá không có con.
5. Gốc có ít nhất 1 khóa nếu cây khác rỗng.

**Định lý chiều cao.** Với n ≥ 1 khóa, h ≤ log_t((n+1)/2). Chứng minh: ở độ sâu 1 có ít nhất 2 node,
độ sâu i có ít nhất 2t^(i−1) node, mỗi node ≥ t − 1 khóa, nên n ≥ 1 + (t−1)·Σ 2t^(i−1) = 2t^h − 1.
Ngược lại mỗi node có ≤ 2t − 1 khóa nên n ≤ (2t)^(h+1) − 1. Chương trình đếm **số mức L = h + 1** (gốc
là mức 1), nên cận được dùng để so sánh là

<p class="center"><b>⌈log_{2t}(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1</b></p>

Ví dụ: page 4 KB, key 16 B, value 100 B cho t = 16; với n = 10⁶ thì 4 ≤ L ≤ 5, nghĩa là **một triệu
khóa chỉ cần đọc tối đa 5 page**. Đó là lý do B-tree dùng cho đĩa: t lớn làm cây rất thấp.

**Chi phí.** Tìm kiếm đọc O(h) = O(log_t n) page và tốn O(t·log_t n) phép so sánh CPU (tìm nhị phân
trong node chỉ còn O(log t · log_t n) = O(log n)). Chèn và xóa một lượt (one-pass) cũng đọc O(h) page.

**Độ đầy.** Khi chèn khóa ngẫu nhiên, độ đầy trung bình của node tiến tới **ln 2 ≈ 69%** (Yao, 1978).
Khi chèn khóa tăng dần, mỗi lần tách 50/50 để lại node bên trái không bao giờ được chèn thêm, nên độ đầy
chỉ khoảng **50%**. Số lần tách trên mỗi lần chèn, tính trung bình, **< 1/(t − 1)**: mỗi lần tách tạo
một node mới, và mỗi node chứa ít nhất t − 1 khóa.

### 2. Thiết kế lưu trữ trên đĩa

Chương trình chia tầng; mỗi tầng chỉ gọi tầng ngay dưới nó:

```
 cmd/bench, cmd/runall, cmd/repl        đo đạc, chạy ma trận thí nghiệm, demo
        │  chỉ dùng interface index.Index (Get/Put/Delete/Scan/Flush/Stats/Check)
 btree                                  thuật toán B-tree + 6 biến thể + bộ kiểm tra bất biến
        │  Fetch / NewPage / Unpin / MarkDirty / FreePage
 storage/bufferpool                     cache page trong RAM, thay thế Clock, ghi lại page bẩn
        │  ReadPage / WritePage / Alloc / Free / Sync
 storage/pager                          file gồm các page cố định, free list, đếm I/O
 storage/page                           định dạng byte của page: header, slotted page, meta, checksum
```

**Pager.** File là dãy page kích thước P; page số `id` nằm ở byte `id × P`. Chỉ chấp nhận P ∈ {4096,
8192, 16384}: bội số của block hệ thống file 4096 B, nên ghi một page không bao giờ phải đọc-sửa-ghi
block. **Page 0 là meta page.** Page bị giải phóng được đưa vào một **free list dạng ngăn xếp LIFO nằm
ngay trong các page trống** (mỗi page trống lưu số page trống kế tiếp), nên không tốn chỗ thêm; `Alloc`
lấy page trống trước khi nới file. Mọi lần đọc và ghi đều được đếm (`IOStats`). Đây là **thước đo
chính** của đề tài.

**Slotted page** (một node = một page):

```
byte 0         40                 free_start      free_end                  P
     [header | slot0 slot1 ... →  |   vùng trống   | ← ô (cell) theo thứ tự đến ]
      40 B     2 B/slot, xếp theo khóa                cell = con trái (8 B) | key | value
header: type, flags (bit lá), số ô, free_start, free_end, page id, aux1 = con phải nhất, CRC32C
```

Slot xếp theo thứ tự khóa nên tìm nhị phân được, còn chèn vào giữa chỉ dịch các slot 2 byte
(≤ 62 B với 31 khóa) chứ không dịch cả ô (≤ 31 × 124 B). Từ bố cục này suy ra **sức chứa**:

<p class="center"><b>K = ⌊(P − 40) / (k + v + 8 + 2)⌋,   t = ⌊(K+1)/2⌋,   node dùng tối đa 2t − 1 khóa</b></p>

Ví dụ P = 4096, k = 16, v = 100: K = ⌊4056/126⌋ = 32, t = 16. Con trỏ con phải nhất nằm trong `aux1`
của header nên không bị trừ. Công thức này cũng cho thấy điều slide 6 của bài giảng nói: **bậc của cây
phụ thuộc tỉ lệ kích thước khóa (và giá trị) so với kích thước page**.

**Meta page** lưu magic `"BTDB"`, phiên bản, page size, key/value size, page gốc, chiều cao, số bản ghi,
đầu và độ dài free list, và băm SHA-256 của `TreeOptions`. Mở lại file với cấu hình khác bị từ chối
(`ErrBadMeta`) thay vì đọc rác. **Checksum CRC32C** được ghi vào mỗi page trước khi ghi xuống đĩa và
kiểm tra khi đọc lên; lật một bit bất kỳ đều bị phát hiện.

**Buffer pool.** Một số frame cố định (5% số page dữ liệu). Truy cập page là `Fetch` (ghim/pin) rồi
`Unpin`; trúng cache thì không tốn I/O và không cấp phát bộ nhớ. Khi cần chỗ, thuật toán **Clock**
(second chance) chọn frame không bị ghim có bit tham chiếu bằng 0; frame bẩn được ghi xuống trước. Mọi
thao tác của cây đều đi qua pool, nên `Fetches` đếm I/O logic (số node chạm vào) và `Reads` của pager
đếm I/O vật lý.

### 3. Thuật toán

**Tìm kiếm** (B-TREE-SEARCH, slide 17): tại mỗi node, tìm nhị phân trên các slot; thấy khóa thì dừng
(có thể dừng ở node trong, vì trong B-tree khóa ở node trong cũng là bản ghi), đến lá mà không thấy thì
trả về "không có", ngược lại đi xuống con c_i nằm giữa hai khóa kề. Viết bằng vòng lặp, mỗi lúc chỉ
ghim 1 page.

**Chèn một lượt** (B-TREE-INSERT, SPLIT-CHILD, INSERT-NONFULL; slide 20 đến 28): nếu gốc đầy, tạo gốc
mới s nhận gốc cũ làm con và tách nó. Đây là **cách duy nhất chiều cao tăng**. Trên đường đi xuống, mọi
con đầy (2t − 1 khóa) bị tách **trước khi** đi vào: khóa giữa (khóa thứ t) lên cha, t − 1 khóa mỗi bên.
Bất biến: node đang đứng không bao giờ đầy, nên luôn còn chỗ cho khóa đi lên, không cần đi ngược lên
trên.

```
SPLIT-CHILD(x, i):  y = con i của x (đầy, 2t−1 khóa); z = node mới
   z ← khóa t+1..2t−1 của y (và các con tương ứng);  y giữ khóa 1..t−1
   chèn khóa t của y vào x ở vị trí i; con i+1 của x ← z
```

**Xóa một lượt** (B-TREE-DELETE, slide 34 đến 43): trước khi đi xuống một con, bảo đảm con đó có
**≥ t** khóa, để xóa xong không phải sửa ngược lên:

| Trường hợp | Điều kiện | Xử lý |
|---|---|---|
| 1 | khóa ở lá | xóa luôn |
| 2a | khóa ở node trong, con trái có ≥ t khóa | thay bằng **khóa liền trước** (predecessor), xóa nó trong con trái |
| 2b | ngược lại, con phải có ≥ t khóa | thay bằng **khóa liền sau** (successor) |
| 2c | cả hai con có t − 1 khóa | **gộp** con trái + khóa + con phải (2t − 1 khóa), giải phóng 1 page |
| 3a | khóa không ở node này; con cần đi có t − 1 khóa, anh em kề có ≥ t | **mượn** 1 khóa qua cha (xoay) |
| 3b | con và các anh em kề đều t − 1 khóa | **gộp** với một anh em; nếu gốc rỗng thì gốc cũ bị bỏ, **chiều cao giảm 1** |

**Duyệt theo thứ tự (Scan)**: duyệt trung thứ tự (con 0, khóa 0, con 1, ...) bằng ngăn xếp tường minh,
ghim nhiều nhất L page cùng lúc.

### 4. Các biến thể (RQ2)

Mỗi biến thể là một "núm vặn" có thật trong các DBMS. Giá trị mặc định là thuật toán của bài giảng.

| Núm (`TreeOptions`) | Mặc định | Biến thể | Ý tưởng, ở đâu dùng |
|---|---|---|---|
| `SplitTiming` | một lượt (tách trước) | **tách khi tràn** (bottom-up) | chèn vào lá trước, chỉ tách node thật sự tràn, đi ngược theo đường đã nhớ (nhiều DBMS làm vậy) |
| `SplitRatio` | 50/50 | **90/10** | khi chèn vượt khóa lớn nhất ở nhánh phải nhất, node trái giữ ~90% (PostgreSQL, InnoDB có tối ưu tương tự cho khóa tăng dần) |
| `Overflow` | tách ngay | **chia lại trước** | node đầy đẩy 1 khóa sang anh em còn chỗ thay vì tách (ý tưởng B*-tree) |
| `Delete` | một lượt (bài giảng) | **sửa thiếu hụt** (bottom-up), **xóa lười** | xóa rồi mới sửa node thiếu khóa khi đi ngược lên; xóa lười chỉ cân bằng khi node **rỗng hẳn** (≥ 1 khóa) |
| `NodeSearch` | nhị phân | **tuần tự** | O(K) so sánh thay vì O(log K) trong một node |

## III. Chương trình và đánh giá

### 1. Cấu trúc chương trình

Viết bằng Go 1.27, chỉ dùng thư viện chuẩn; biểu đồ bằng Python (pandas, matplotlib).

| Gói | Vai trò | Dòng code | Test |
|---|---|---|---|
| `storage/pager` | file page cố định, free list, đếm I/O | 265 | 15 |
| `storage/page` | header, slotted page, meta, CRC32C, công thức sức chứa | 385 | 12 |
| `storage/bufferpool` | Clock, pin, page bẩn, checksum | 224 | 7 |
| `btree` | tìm, chèn, xóa, scan, 6 biến thể, bộ kiểm tra bất biến | {{BTREE_LOC}} | 17 (+96 test con) |
| `bench/workload`, `bench/runner` | sinh workload W1–W7, Zipf; một lần đo → một dòng CSV | 558 | 5 |
| `cmd/bench`, `cmd/runall`, `cmd/repl` | chạy một lần đo, chạy ma trận (tiếp tục được nếu dừng giữa chừng), demo | 418 | |

**Kiểm chứng tính đúng** (trước khi tin bất kỳ con số nào):

- Các ví dụ của bài giảng (slide 30 đến 33, 45 đến 49) được phát lại **từng bước**, so từng node.
- **Bộ kiểm tra bất biến** `Check()` duyệt toàn cây, kiểm 5 tính chất ở II.1, số bản ghi, không còn page
  bị ghim, và mọi page của file hoặc thuộc cây, hoặc nằm trong free list (không rò rỉ page).
- **Differential test:** 20.000 thao tác ngẫu nhiên (chèn, xóa, đọc, quét) chạy song song trên cây và
  trên một `map` của Go, so mọi kết quả, cho **tất cả 48 tổ hợp hợp lệ của `TreeOptions`** ở t = 2 và
  t = 3, cộng 200.000 thao tác ở sức chứa thật (t = 16).
- Mỗi lần đo của benchmark tự chạy `Check()` ở cuối và các kiểm tra hợp lý (sanity): hit + miss =
  fetch; lookup cache lạnh đọc không quá L page.

### 2. Phương pháp đo

Mỗi lần chạy: **nạp** N bản ghi (theo thứ tự đã chọn) → `Flush` → đóng → **mở lại** (buffer pool rỗng,
"lạnh") → **đo** M thao tác → `Flush`. Bộ đếm được chụp trước và sau mỗi pha. Pha nạp cho số liệu
RQ1 về xây cây (chiều cao, độ đầy, số lần tách); pha đo cho chi phí mỗi thao tác. Mỗi cấu hình chạy
**3 lần** với seed khác nhau (RQ1: 90 lần chạy, RQ2: 178 lần chạy, gồm 10 lần lặp một cấu hình để đo
mức nhiễu). Biểu đồ vẽ **trung vị**, thanh sai số là min đến max của các lần lặp.

{{RQ1}}

{{RQ2}}

### 5. Các yếu tố có thể ảnh hưởng tính hợp lệ

- **Cache hai tầng của WSL2** (Linux page cache và cache của Windows cho đĩa VHDX) và CPU dùng chung:
  ảnh hưởng **thời gian**, không ảnh hưởng **số page I/O**. Vì vậy mọi kết luận và tiêu chí chọn biến
  thể dựa trên I/O; throughput chỉ dùng phân xử khi chênh lệch I/O dưới 5%.
- **Mức nhiễu** đo bằng cách chạy lại một cấu hình 10 lần (bảng ở III.4): số page I/O gần như không đổi
  giữa các lần, còn throughput dao động rõ hơn.
- **Phạm vi N** dừng ở 10⁷ bản ghi; xu hướng logarit của chiều cao đã thấy rõ từ 10⁴ đến 10⁷.
- **Fill factor** ở đây là tỉ lệ ô khóa được dùng, Records / (số node × (2t − 1)), đúng đại lượng của lý
  thuyết; nó khác định nghĩa theo byte trong SPEC §5.4 một hằng số.

## IV. Tính sáng tạo

1. **Cài trên đĩa thật và đo bằng page I/O**, thay vì chỉ phân tích hoặc chỉ đo thời gian. Số page đọc
   và ghi là thước đo mang đi được giữa các môi trường (máy ảo cloud, NVMe, WSL); nhờ đó so trực tiếp
   được với định lý của bài giảng. Mọi tầng của một storage engine thật đều có: pager, slotted page,
   meta page, free list nằm trong file, checksum, buffer pool Clock.
2. **Bám sát bài giảng, có kiểm chứng tự động**: thuật toán mặc định là đúng B-TREE-INSERT và
   B-TREE-DELETE của bài giảng, và các hình trên slide được phát lại thành test. Demo REPL in cây kèm số
   page sau từng lệnh, nên trước người chấm có thể chạy lại đúng các ví dụ trên slide.
3. **Biến thể là các núm vặn có thật trong DBMS** (tách 90/10 cho khóa tăng dần, xóa lười, chia lại kiểu
   B*-tree, tách bottom-up), được so sánh định lượng theo workload, rồi tóm lại thành **bảng quyết
   định** dùng được khi chọn cấu hình cho dự án thật.
4. **Kiểm thử phát hiện lỗi thật**: differential test trên 48 tổ hợp, bộ kiểm tra bất biến và kiểm tra
   free list đã bắt được các lỗi trong lúc làm, ví dụ một lỗi mất dữ liệu: file 2 page 4 KB mở lại với
   page 8 KB trông giống "file mới 1 page" và có thể bị ghi đè. Lỗi này nay bị chặn bằng kiểm tra meta
   page.
5. **Kiến trúc mở rộng** theo lộ trình RQ3 đến RQ6: mọi cấu trúc cài cùng interface `index.Index`, đăng ký
   theo tên, dùng chung pager, buffer pool và bộ đo. Thêm B+tree (RQ3), extendible hash (RQ4), LSM-tree
   (RQ5) không phải sửa bộ đo, rồi RQ6 so sánh cả bốn trên cùng ma trận workload.

**Hướng phát triển:** nạp hàng loạt (bulk-load) từ dữ liệu đã sắp; khóa độ dài thay đổi với overflow
page; WAL để phục hồi sau sự cố; và các cấu trúc của RQ3 đến RQ5.

## Tài liệu tham khảo

1. T. Cormen, C. Leiserson, R. Rivest, C. Stein. *Introduction to Algorithms*, 3rd ed., chương 18 (B-Trees).
2. Bài giảng môn học, *Lecture 6: B-Tree*.
3. A. C. Yao. "On random 2–3 trees." *Acta Informatica* 9, 1978 (độ đầy ln 2 ≈ 69%).
4. G. Graefe. "Modern B-Tree Techniques." *Foundations and Trends in Databases* 3(4), 2011.
5. B. Cooper et al. "Benchmarking Cloud Serving Systems with YCSB." *SoCC* 2010.
6. J. Gray et al. "Quickly Generating Billion-Record Synthetic Databases." *SIGMOD* 1994 (bộ sinh Zipf).
7. SQLite, *Database File Format* (slotted page, freelist); PostgreSQL, `src/backend/access/nbtree/README`.

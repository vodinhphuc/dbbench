# B-tree trên đĩa: cài đặt, đo đạc và so sánh với lý thuyết

<p class="center"><b>Báo cáo đồ án môn Cấu trúc dữ liệu và Giải thuật</b><br>
Dự án <code>dbbench</code>, giai đoạn 1: RQ1 và RQ2 · Mã nguồn: <code>github.com/vodinhphuc/dbbench</code></p>

[TOC]

## I. Bài toán

### 1. Bối cảnh và động lực

Khi xây dựng một hệ thống thật, ta phải chọn cách cơ sở dữ liệu lưu và tìm dữ liệu trên đĩa: B-tree,
B+tree, bảng băm hay LSM-tree. Mỗi cấu trúc mạnh ở một kiểu tải và yếu ở kiểu khác. Sách giáo khoa cho
ta độ phức tạp tiệm cận, nhưng lựa chọn thực tế còn phụ thuộc kích thước page, kích thước key và giá
trị, thứ tự key được insert, tỉ lệ đọc/ghi và độ "nóng" của key.

Mục tiêu dài hạn của dự án là **một hệ thống đo** các cấu trúc dữ liệu dùng trong cơ sở dữ liệu, để
hiểu điểm mạnh và yếu của từng cấu trúc, rồi dựa vào tính chất của dữ liệu và workload mà chọn cấu
hình cho dự án thật. Báo cáo này là **giai đoạn 1**: B-tree trên đĩa, đúng như bài giảng (Lecture 6 =
CLRS chương 18). Các giai đoạn sau (B+tree, hash, LSM: RQ3 đến RQ6) dùng lại cùng nền lưu trữ và bộ đo
(mục IV).

### 2. Phát biểu bài toán

Hai câu hỏi nghiên cứu:

- **RQ1.** Một B-tree cài trên đĩa thật (page cố định, buffer pool có giới hạn) có hành xử đúng như lý
  thuyết không? Cụ thể: chiều cao so với định lý h ≤ log_t((n+1)/2), số page phải đọc cho một lần tìm,
  fill factor của node và số lần split node trên mỗi lần insert.
- **RQ2.** Các **variant cài đặt** của cùng một B-tree (lúc split node, tỉ lệ split, redistribute khi
  split, ba chiến lược delete, tìm trong node) khác nhau thế nào theo workload, và nên chọn variant nào?

**Input** của một lần đo:

| Nhóm | Tham số |
|---|---|
| Cấu hình chỉ mục | page size P ∈ {4096, 8192, 16384} B, key size k, value size v, `TreeOptions` (6 lựa chọn, mục II.4) |
| Dữ liệu | N bản ghi được nạp trước, thứ tự nạp (tăng dần hoặc ngẫu nhiên) |
| Workload | W1 đến W7 (bảng dưới), M thao tác được đo, phân phối key uniform hoặc Zipf (θ = 0,99) |
| Môi trường | buffer pool = 5% số page dữ liệu, `Flush` (fsync) sau mỗi 1000 thao tác ghi |

| Mã | Workload | Mã | Workload |
|---|---|---|---|
| W1 | insert key tăng dần | W5 | 50% đọc, 50% cập nhật (YCSB-A) |
| W2 | insert key ngẫu nhiên | W6 | 95% quét ngắn, 5% insert (YCSB-E) |
| W3 | 100% đọc theo key (YCSB-C) | W7 | 50% insert, 50% delete key đang có |
| W4 | 95% đọc, 5% cập nhật (YCSB-B) | | |

**Output:** một dòng CSV mỗi lần chạy với các chi phí đo được: số page đọc và ghi trên đĩa mỗi thao
tác, số lần truy cập page qua buffer pool, chiều cao L, fill factor, số lần split/merge/borrow, throughput và
latency p50/p99. Từ đó ta có các biểu đồ **so với lý thuyết** (RQ1), **so giữa các cấu hình** (RQ2), và
một **bảng quyết định**: tính chất workload → variant nên dùng.

### 3. Giả định

- Key và giá trị có **kích thước cố định** trong một file (default key 16 B, value 100 B). Nhờ vậy số
  key tối đa của một node là một hằng số K, đúng như mô hình lý thuyết.
- Key so sánh theo byte (`bytes.Compare`); key số nguyên được mã hóa big-endian để thứ tự byte trùng
  thứ tự số.
- Một luồng ghi, không lock. Dữ liệu chỉ bền vững sau `Flush`; không có WAL hay phục hồi sau
  sự cố (crash). Đây là phạm vi của đồ án, không phải của một DBMS hoàn chỉnh.
- Đơn vị chi phí là **page I/O**: mỗi lần đọc hoặc ghi một page qua `pread`/`pwrite`.

### 4. Ràng buộc và điều kiện

- **Dữ liệu:** N từ 10⁴ đến 10⁷ bản ghi; key 8 đến 64 B; value 16 đến 500 B. File lớn nhất khoảng
  2,5 GB (N = 10⁷, page 4 KB, nạp tăng dần).
- **Thời gian:** mỗi lần chạy vài giây tới khoảng một phút; toàn bộ ma trận RQ1 + RQ2 (268 lần
  chạy) xong trong khoảng 24 phút (RQ1: 12,4 phút; RQ2: 11,5 phút) trên máy đo.
- **Bộ nhớ:** buffer pool chỉ bằng **5% số page dữ liệu**, nên cây không bao giờ nằm gọn trong RAM
  "một cách tình cờ": mọi lần đọc page không có trong pool đều thành một lần đọc đĩa và được đếm.
- **Điều kiện thực tế:** trong dự án thật, cơ sở dữ liệu chạy trên rất nhiều loại hạ tầng (máy ảo
  cloud, đĩa ảo qua mạng, NVMe cục bộ), mỗi loại có độ trễ khác nhau gấp nhiều lần. Vì vậy **môi trường
  không phải biến của nghiên cứu**: kết luận chính dựa trên **số page I/O**, là con số chỉ phụ thuộc
  thuật toán và cấu hình, mang sang máy khác vẫn đúng. Thời gian chỉ là số liệu phụ, luôn ghi kèm môi
  trường. Máy đo là một ví dụ thực tế của kiểu "máy ảo": WSL2 (kernel 6.18) trên Windows, ext4 nằm
  trong đĩa ảo VHDX, 20 CPU dùng chung với Windows, 31 GiB RAM. Lớp cache của hệ điều hành không delete
  được (cần quyền root), nên latency có thể tốt hơn thực tế; số page đọc thì không bị ảnh hưởng vì ta
  đếm ngay tại lệnh `pread`.

### 5. Ví dụ input và output

Input: cây của bài giảng (slide 30), t = 3 (mỗi node 2 đến 5 key), lần lượt insert B, Q, L, F rồi delete
F, M, G, D, B. Output do chương trình in ra (lệnh `tree` của REPL), vẽ lại thành hình:

<img src="figures/fig_lecture_insert.png" alt="Các bước insert của bài giảng, vẽ từ output của chương trình">
<p class="caption">Hình 1. Insert B, Q, L, F vào cây slide 30 (t = 3). Viền cam: page vừa thay đổi; pN: số page trên đĩa. Vẽ trực tiếp từ output của engine.</p>

<img src="figures/fig_lecture_delete.png" alt="Các bước delete của bài giảng">
<p class="caption">Hình 2. Delete F, M, G, D, B: lần lượt các case 1, 2a, 2c, 3b, 3a. Sau case 3b root rỗng và chiều cao giảm từ 3 xuống 2.</p>

Mỗi bước khớp đúng hình trên slide 30 đến 33 và 45 đến 49 (được kiểm tự động trong
`btree/lecture_test.go`). Kèm theo mỗi lệnh, chương trình in chi phí, ví dụ lần split khi insert Q:
`page fetches 5 · disk reads 1, writes 0`. Lần đọc đĩa duy nhất đó là để lấy page 1 từ danh sách
page trống (free list) cho node mới, nên `p1[U V]` xuất hiện ở hình cuối.

## II. Giải pháp

### 1. Lý thuyết B-tree (CLRS 18, Lecture 6)

Một B-tree với minimum degree **t ≥ 2** là search tree nhiều nhánh thỏa 5 tính chất:

1. Mỗi node x lưu n[x] key **tăng dần**; mọi key trong subtree thứ i nằm giữa key thứ i−1 và thứ i
   của x (tính chất search tree).
2. Mỗi node trừ root có **ít nhất t − 1** key; mọi node có **nhiều nhất 2t − 1** key (node "đầy").
3. **Mọi leaf có cùng độ sâu** (bằng chiều cao h).
4. Internal node có n[x] key thì có đúng n[x] + 1 con; leaf không có con.
5. Root có ít nhất 1 key nếu cây khác rỗng.

**Định lý chiều cao.** Với n ≥ 1 key, h ≤ log_t((n+1)/2). Chứng minh: ở độ sâu 1 có ít nhất 2 node,
độ sâu i có ít nhất 2t^(i−1) node, mỗi node ≥ t − 1 key, nên n ≥ 1 + (t−1)·Σ 2t^(i−1) = 2t^h − 1.
Ngược lại mỗi node có ≤ 2t − 1 key nên n ≤ (2t)^(h+1) − 1. Chương trình đếm **số mức L = h + 1** (root
là mức 1), nên cận được dùng để so sánh là

<p class="center"><b>⌈log_{2t}(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1</b></p>

Ví dụ: page 4 KB, key 16 B, value 100 B cho t = 16; với n = 10⁶ thì 4 ≤ L ≤ 5, nghĩa là **một triệu
key chỉ cần đọc tối đa 5 page**. Đó là lý do B-tree dùng cho đĩa: t lớn làm cây rất thấp.

**Chi phí.** Search đọc O(h) = O(log_t n) page và tốn O(t·log_t n) phép so sánh CPU (binary search
trong node chỉ còn O(log t · log_t n) = O(log n)). One-pass insert và one-pass delete cũng đọc O(h) page.

**Fill factor.** Khi insert key ngẫu nhiên, fill factor trung bình của node tiến tới **ln 2 ≈ 69%** (Yao, 1978).
Khi insert key tăng dần, mỗi lần split 50/50 để lại node bên trái không bao giờ được insert thêm, nên fill factor
chỉ khoảng **50%**. Số lần split trên mỗi lần insert, tính trung bình, **< 1/(t − 1)**: mỗi lần split tạo
một node mới, và mỗi node chứa ít nhất t − 1 key.

### 2. Thiết kế lưu trữ trên đĩa

Chương trình chia tầng; mỗi tầng chỉ gọi tầng ngay dưới nó:

<img src="figures/fig_layers.png" alt="Các tầng của chương trình">
<p class="caption">Hình 3. Các tầng của chương trình và lời gọi giữa hai tầng kề nhau.</p>

**Pager.** File là dãy page kích thước P; page số `id` nằm ở byte `id × P`. Chỉ chấp nhận P ∈ {4096,
8192, 16384}: bội số của block hệ thống file 4096 B, nên ghi một page không bao giờ phải đọc-sửa-ghi
block. **Page 0 là meta page.** Page bị giải phóng được đưa vào một **free list dạng ngăn xếp LIFO nằm
ngay trong các page trống** (mỗi page trống lưu số page trống kế tiếp), nên không tốn chỗ thêm; `Alloc`
lấy page trống trước khi nới file. Mọi lần đọc và ghi đều được đếm (`IOStats`). Đây là **thước đo
chính** của đề tài.

<img src="figures/fig_file.png" alt="File gồm các page và free list">
<p class="caption">Hình 4. File là dãy page; page id × P là offset. Các free page nối thành một LIFO stack qua aux1.</p>

**Slotted page** (một node = một page):

<img src="figures/fig_slotted.png" alt="Slotted page">
<p class="caption">Hình 5. Slotted page, số liệu của một leaf thật (page 4 KB, key 16 B, value 100 B, 23 cell).</p>

Slot xếp theo thứ tự key nên binary search được, còn insert vào giữa chỉ dịch các slot 2 byte
(≤ 62 B với 31 key) chứ không dịch cả cell (≤ 31 × 124 B). Từ bố cục này suy ra **sức chứa**:

<p class="center"><b>K = ⌊(P − 40) / (k + v + 8 + 2)⌋,   t = ⌊(K+1)/2⌋,   node dùng tối đa 2t − 1 key</b></p>

Ví dụ P = 4096, k = 16, v = 100: K = ⌊4056/126⌋ = 32, t = 16. Con trỏ con phải nhất nằm trong `aux1`
của header nên không bị trừ. Công thức này cũng cho thấy điều slide 6 của bài giảng nói: **bậc của cây
phụ thuộc tỉ lệ kích thước key (và giá trị) so với kích thước page**.

**Meta page** lưu magic `"BTDB"`, phiên bản, page size, key/value size, page root, chiều cao, số bản ghi,
đầu và độ dài free list, và băm SHA-256 của `TreeOptions`. Mở lại file với cấu hình khác bị từ chối
(`ErrBadMeta`) thay vì đọc rác. **Checksum CRC32C** được ghi vào mỗi page trước khi ghi xuống đĩa và
kiểm tra khi đọc lên; lật một bit bất kỳ đều bị phát hiện.

**Buffer pool.** Một số frame cố định (5% số page dữ liệu). Truy cập page là `Fetch` (pin/pin) rồi
`Unpin`; trúng cache thì không tốn I/O và không cấp phát bộ nhớ. Khi cần chỗ, thuật toán **Clock**
(second chance) chọn frame không bị pin có bit tham chiếu bằng 0; dirty frame được ghi xuống trước. Mọi
thao tác của cây đều đi qua pool, nên `Fetches` đếm I/O logic (số node chạm vào) và `Reads` của pager
đếm I/O vật lý.

### 3. Thuật toán

**Search** (B-TREE-SEARCH, slide 17): tại mỗi node, binary search trên các slot; thấy key thì dừng
(có thể dừng ở internal node, vì trong B-tree key ở internal node cũng là bản ghi), đến leaf mà không thấy thì
trả về "không có", ngược lại đi xuống con c_i nằm giữa hai key kề. Viết bằng vòng lặp, mỗi lúc chỉ
pin 1 page.

**One-pass insert** (B-TREE-INSERT, SPLIT-CHILD, INSERT-NONFULL; slide 20 đến 28): nếu root đầy, tạo root
mới s nhận root cũ làm con và split nó. Đây là **cách duy nhất chiều cao tăng**. Trên đường đi xuống, mọi
con đầy (2t − 1 key) bị split **trước khi** đi vào: key giữa (key thứ t) lên cha, t − 1 key mỗi bên.
Invariant: node đang đứng không bao giờ đầy, nên luôn còn chỗ cho key đi lên, không cần đi ngược lên
trên.

```
SPLIT-CHILD(x, i):  y = con i của x (đầy, 2t−1 key); z = node mới
   z ← key t+1..2t−1 của y (và các con tương ứng);  y giữ key 1..t−1
   insert key t của y vào x ở vị trí i; con i+1 của x ← z
```

<img src="figures/fig_split_child.png" alt="SPLIT-CHILD">
<p class="caption">Hình 6. SPLIT-CHILD trên cây slide 30 khi insert Q: key giữa T lên node cha, nửa phải sang page mới.</p>

**One-pass delete** (B-TREE-DELETE, slide 34 đến 43): trước khi đi xuống một con, bảo đảm con đó có
**≥ t** key, để delete xong không phải sửa ngược lên:

| Case | Điều kiện | Xử lý |
|---|---|---|
| 1 | key ở leaf | delete luôn |
| 2a | key ở internal node, con trái có ≥ t key | thay bằng **predecessor**, delete nó trong con trái |
| 2b | ngược lại, con phải có ≥ t key | thay bằng **successor** |
| 2c | cả hai con có t − 1 key | **merge** con trái + key + con phải (2t − 1 key), giải phóng 1 page |
| 3a | key không ở node này; con cần đi có t − 1 key, sibling kề có ≥ t | **borrow** 1 key qua cha (xoay) |
| 3b | con và các sibling kề đều t − 1 key | **merge** với một sibling; nếu root rỗng thì root cũ bị bỏ, **chiều cao giảm 1** |

**Duyệt theo thứ tự (Scan)**: duyệt trung thứ tự (con 0, key 0, con 1, ...) bằng ngăn xếp tường minh,
pin nhiều nhất L page cùng lúc.

### 4. Các variant (RQ2)

Mỗi variant là một "núm vặn" có thật trong các DBMS. Giá trị default là thuật toán của bài giảng.

| Núm (`TreeOptions`) | Default | Variant | Ý tưởng, ở đâu dùng |
|---|---|---|---|
| `SplitTiming` | one-pass (split trước) | **split on overflow** (bottom-up) | insert vào leaf trước, chỉ split node thật sự tràn, đi ngược theo đường đã nhớ (nhiều DBMS làm vậy) |
| `SplitRatio` | 50/50 | **90/10** | khi insert vượt key lớn nhất ở nhánh phải nhất, node trái giữ ~90% (PostgreSQL, InnoDB có tối ưu tương tự cho key tăng dần) |
| `Overflow` | split ngay | **redistribute** | node đầy đẩy 1 key sang sibling còn chỗ thay vì split (ý tưởng B*-tree) |
| `Delete` | one-pass (bài giảng) | **fix underflow** (bottom-up), **lazy delete** | delete rồi mới sửa node thiếu key khi đi ngược lên; lazy delete chỉ cân bằng khi node **rỗng hẳn** (≥ 1 key) |
| `NodeSearch` | binary | **linear** | O(K) so sánh thay vì O(log K) trong một node |

## III. Chương trình và đánh giá

### 1. Cấu trúc chương trình

Viết bằng Go 1.27, chỉ dùng thư viện chuẩn; biểu đồ bằng Python (pandas, matplotlib).

| Gói | Vai trò | Dòng code | Test |
|---|---|---|---|
| `storage/pager` | file page cố định, free list, đếm I/O | 265 | 15 |
| `storage/page` | header, slotted page, meta, CRC32C, công thức sức chứa | 385 | 12 |
| `storage/bufferpool` | Clock, pin, dirty page, checksum | 224 | 7 |
| `btree` | tìm, insert, delete, scan, 6 variant, invariant checker | 1622 | 17 (+96 test con) |
| `bench/workload`, `bench/runner` | sinh workload W1–W7, Zipf; một lần đo → một dòng CSV | 558 | 5 |
| `cmd/bench`, `cmd/runall`, `cmd/repl`, `cmd/web` | chạy một lần đo, chạy ma trận (tiếp tục được nếu dừng giữa chừng), demo REPL và giao diện web | 418 | |

**Kiểm chứng tính đúng** (trước khi tin bất kỳ con số nào):

- Các ví dụ của bài giảng (slide 30 đến 33, 45 đến 49) được phát lại **từng bước**, so từng node.
- **Invariant checker** `Check()` duyệt toàn cây, kiểm 5 tính chất ở II.1, số bản ghi, không còn page
  bị pin, và mọi page của file hoặc thuộc cây, hoặc nằm trong free list (không rò rỉ page).
- **Differential test:** 20.000 thao tác ngẫu nhiên (insert, delete, đọc, quét) chạy song song trên cây và
  trên một `map` của Go, so mọi kết quả, cho **tất cả 48 tổ hợp hợp lệ của `TreeOptions`** ở t = 2 và
  t = 3, cộng 200.000 thao tác ở sức chứa thật (t = 16).
- Mỗi lần đo của benchmark tự chạy `Check()` ở cuối và các kiểm tra hợp lý (sanity): hit + miss + số page mới cấp =
  fetch; lookup cache lạnh đọc không quá L page.

### 2. Phương pháp đo

Mỗi lần chạy: **nạp** N bản ghi (theo thứ tự đã chọn) → `Flush` → đóng → **mở lại** (buffer pool rỗng,
"lạnh") → **đo** M thao tác → `Flush`. Bộ đếm được chụp trước và sau mỗi pha. Pha nạp cho số liệu
RQ1 về xây cây (chiều cao, fill factor, số lần split); pha đo cho chi phí mỗi thao tác. Mỗi cấu hình chạy
**3 lần** với seed khác nhau (RQ1: 90 lần chạy, RQ2: 178 lần chạy, gồm 10 lần lặp một cấu hình để đo
mức nhiễu). Biểu đồ vẽ **trung vị**, thanh sai số là min đến max của các lần lặp.

### 3. RQ1: B-tree có hành xử đúng như lý thuyết không?

Cấu hình: key 16 B, value 100 B; N = 10⁴ đến 10⁷; page 4, 8, 16 KB; nạp ngẫu nhiên hoặc tăng dần; mỗi ô
3 lần lặp (con số là trung vị). Sau khi nạp, đo 200.000 lookup với cache lạnh (W3, uniform).

{{include data/rq1_nsweep.md}}

<img src="figures/rq1_height.png" alt="Chiều cao đo được so với cận lý thuyết">

**(a) Chiều cao: 24/24 ô nằm trong cận của định lý.** Với page 4 KB (t = 16), L tăng 3 → 4 → 5 → 6 khi
N tăng 10 lần mỗi bước, đúng dạng logarit. Page lớn hơn làm t tăng nên cây thấp hơn: ở N = 10⁷, L = 6 /
5 / 4 với page 4 / 8 / 16 KB. Cây luôn nằm ở **nửa trên** của khoảng cận vì node chỉ đầy ~69%: số con
thực tế khoảng 0,69 × 2t, không phải 2t.

<img src="figures/rq1_fill.png" alt="Fill factor theo thứ tự nạp">

**(b) Fill factor: khớp lý thuyết đến chữ số thứ hai.** Key ngẫu nhiên: 0,685 đến 0,702, đúng giá trị
ln 2 ≈ 0,693 của Yao (1978), và không phụ thuộc N hay page size. Key tăng dần: 0,484 đến 0,497, tức
~50%. Lý do: mỗi lần split, nửa trái giữ t−1 key và không bao giờ nhận thêm key nào nữa, vì mọi key
sau đều lớn hơn.

<img src="figures/rq1_splits.png" alt="Số lần split trên mỗi lần insert">

**(c) Số lần split trên mỗi lần insert: luôn ≤ 1/(t−1).** Key ngẫu nhiên: 0,047 với t = 16 (cận 0,067);
0,023 với t = 32 (cận 0,032); 0,011 với t = 65 (cận 0,016). Key tăng dần **chạm đúng cận** (0,067 /
0,032 / 0,016), vì mỗi node mới nhận đúng t−1 key rồi lại split. Đây là worst case của định
lý, và chương trình đo ra đúng case đó.

<img src="figures/rq1_reads_per_lookup.png" alt="Số page đọc mỗi lookup">

**(d) Số page đọc mỗi lookup: ≤ L, và thấp hơn L nhiều.** Ở N = 10⁶, page 4 KB, L = 5 nhưng mỗi lookup
chỉ đọc 1,43 page từ đĩa. Buffer pool (5% số page) giữ sẵn root và các mức trên (chúng ít page và được
mọi lookup chạm vào), nên chỉ 1 đến 2 mức dưới cùng phải đọc đĩa. Lý thuyết đếm **truy cập node**
(= L, ở đây khoảng 5 fetch/lookup); pool biến phần lớn truy cập đó thành hit. Cây nạp tăng dần đọc
nhiều hơn (1,67 so với 1,43) vì đầy ~50% nên có nhiều page hơn, và pool 5% che được ít hơn. Page 16 KB
giảm xuống ~1,0 page/lookup ở mọi N ≥ 10⁶.

**(e) Ghi mỗi lần insert.** Key tăng dần: chỉ 0,07 page ghi/insert (4 KB), vì mọi lần insert rơi vào cùng
đường phải nhất, đường này nằm trong pool và chỉ được ghi khi `Flush`. Key ngẫu nhiên: ~1 page/insert
khi N lớn, vì leaf bị đẩy khỏi pool trước khi được insert lần sau. Đây là lý do thực tế của lời khuyên
"dùng key tăng dần cho primary key" (ví dụ auto-increment trong InnoDB).

**(f) Kích thước key và giá trị (N = 10⁶, page 4 KB): đúng công thức K = ⌊(P−40)/(k+v+10)⌋.**

{{include data/rq1_keyvalue.md}}

Giá trị lớn thì K giảm mạnh: value 500 B chỉ còn K = 7 (t = 4), cây cao L = 9, mỗi lookup đọc 2,34 page,
và file lớn gấp 4,6 lần so với value 100 B. Value 16 B cho K = 96, L = 4, chỉ 1,09 page/lookup. Key 8 → 16 B
gần như không đổi gì, vì cell bị giá trị chiếm phần lớn. Hệ quả thiết kế: **không nên để giá trị
lớn nằm trong node**. Nên lưu riêng và trỏ tới (cách làm của B+tree và các DBMS với dữ liệu lớn).

**Thời gian.** Số lookup/s giảm khi N tăng (1,57 triệu → 0,32 triệu ở 4 KB), theo số page phải đọc.
Page 16 KB đọc ít page hơn nhưng lookup/s lại thấp hơn, vì mỗi lần đọc chép 16 KB và binary search trên
node 129 key. Trên WSL2, thời gian bị cache hai tầng chi phối (mục 5), nên các kết luận ở trên dựa
vào số page.

### 4. RQ2: Variant nào tốt cho workload nào?

Cấu hình: N = 10⁶ bản ghi nạp ngẫu nhiên, page 4 KB, key 16 B, value 100 B, pool 5%; đo M = 200.000 thao
tác; 7 cấu hình (default + 6 variant ở II.4) × 8 ô workload × 3 lần lặp. **Variant áp dụng cả khi
nạp**, nên cây được xây theo đúng variant đó. Tiêu chí chọn (SPEC §6.4): I/O trung vị mỗi thao tác thấp
nhất; các variant cách nhau dưới 5% I/O thì chọn variant có throughput cao hơn.

<img src="figures/rq2_io_per_op.png" alt="I/O mỗi thao tác theo variant">

**Bảng quyết định:**

{{include data/rq2_decision.md}}

Kết luận cho từng variant:

1. **90/10 split: thắng rõ khi insert key tăng dần (W1), giảm 42% số page ghi** (0,041 so với 0,071).
   Node trái giữ 90% nên ít lần split và ít page mới hơn; fill factor của toàn cây tăng từ 0,644 lên 0,715
   chỉ sau 200.000 lần insert. Với key ngẫu nhiên (W2 đến W7), variant này **không khác gì default**,
   vì nó chỉ kích hoạt trên đường phải nhất. Rủi ro gần như bằng không, nên đây là lựa chọn tốt cho
   bảng có key tăng dần (id, timestamp).
2. **Redistribute before split: con dao hai lưỡi.** Cây nạp với variant này đầy 0,82 thay vì 0,69, nên
   có ít page hơn khoảng 16%, pool che được nhiều hơn, và **đọc ít hơn 11 đến 13%** (W3, W5). Nhưng khi
   insert key ngẫu nhiên (W2), mỗi lần node đầy phải đọc sibling và ghi 3 page: **I/O tăng 59%** (4,10 so
   với 2,57), tệ nhất trong cả bảng; W7 cũng tệ hơn default 6%. Hợp với dữ liệu ít ghi, đọc nhiều
   (tương tự lý do B*-tree và `FILLFACTOR` cao khi dữ liệu ít đổi).
3. **Lazy delete: thắng khi delete nhiều (W7 uniform, −5,3% I/O)** vì bỏ được phần lớn các lần borrow và merge.
   Fill factor giảm nhẹ (0,657 so với 0,663). Ở W7 zipf nó cũng có I/O thấp nhất (2,098), nhưng chỉ hơn split
   bottom-up 2,8%, nên theo tiêu chí §6.4 bottom-up được chọn vì throughput cao hơn.
4. **Split on overflow (bottom-up): I/O như default** (chênh 0,3 đến 0,5%), đúng như lý thuyết: cuối cùng
   cả hai đều split đúng các node đầy. Khác biệt nằm ở **truy cập logic**: Put default đi xuống **hai
   lần** (lần đầu tìm xem key đã có chưa, vì ghi đè thì không được split gì; lần sau mới insert), nên
   khoảng 10 fetch/insert so với khoảng 5 của bottom-up. Lần đi thứ hai trúng hết trong pool, nên số page
   đọc từ đĩa như nhau.
5. **Delete fix underflow (bottom-up):** như default ở mọi ô (W7: 2,624 so với 2,632).
6. **Linear node search: I/O giống hệt default** (đúng như dự đoán: chỉ đổi CPU), nhưng chậm hơn
   khi node chạm nhiều: W1 chỉ đạt 0,91 triệu op/s so với 1,65 triệu (−45%), vì mỗi node tốn O(K) phép
   so sánh thay vì O(log K).

Hai kiểm tra chéo cho thấy số liệu đáng tin: (i) variant delete cho **đúng cùng số I/O** với default ở
các workload không delete (W1 đến W5); (ii) linear search cho **cùng I/O** ở mọi ô. Nếu bộ đo sai hay có
nhiễu ngẫu nhiên thì hai điều này đã không xảy ra.

**Mức nhiễu:** W5 uniform, cấu hình default, chạy lại 10 lần với 10 seed:

{{include data/rq2_noise.md}}

Số page I/O dao động chỉ **0,5%** giữa các lần, nhỏ hơn mọi khác biệt được kết luận ở trên (≥ 5%), còn
throughput dao động 6% và p99 tới 12%. Điều này xác nhận lựa chọn dùng I/O làm tiêu chí chính.

Số liệu đầy đủ của mọi ô: phụ lục A.

### 5. Các yếu tố có thể ảnh hưởng tính hợp lệ

- **Cache hai tầng của WSL2** (Linux page cache và cache của Windows cho đĩa VHDX) và CPU dùng chung:
  ảnh hưởng **thời gian**, không ảnh hưởng **số page I/O**. Vì vậy mọi kết luận và tiêu chí chọn biến
  thể dựa trên I/O; throughput chỉ dùng phân xử khi chênh lệch I/O dưới 5%.
- **Mức nhiễu** đo bằng cách chạy lại một cấu hình 10 lần (bảng ở III.4): số page I/O gần như không đổi
  giữa các lần, còn throughput dao động rõ hơn.
- **Phạm vi N** dừng ở 10⁷ bản ghi; xu hướng logarit của chiều cao đã thấy rõ từ 10⁴ đến 10⁷.
- **Một kiểm tra sanity ban đầu bị sai và đã được sửa:** quy tắc "hit + miss = fetch" quên rằng
  cấp page mới (`NewPage`) cũng tính là một fetch nhưng không đọc gì. 84/178 lần chạy RQ2 (những lần có
  split internal node pha đo) bị đánh dấu sai. Kiểm lại: ở cả 178 dòng, fetch − hit − miss **đúng bằng** số
  page mới cấp (số lần split + số lần split root). Vậy số liệu đúng, chỉ quy tắc sai. Quy tắc đã sửa thành
  hit + miss + page mới = fetch, có thêm cột `new_pages` trong CSV.
- **Fill factor** ở đây là tỉ lệ slot key được dùng, Records / (số node × (2t − 1)), đúng đại lượng của lý
  thuyết; nó khác định nghĩa theo byte trong SPEC §5.4 một hằng số.

## IV. Tính sáng tạo

1. **Cài trên đĩa thật và đo bằng page I/O**, thay vì chỉ phân tích hoặc chỉ đo thời gian. Số page đọc
   và ghi là thước đo mang đi được giữa các môi trường (máy ảo cloud, NVMe, WSL); nhờ đó so trực tiếp
   được với định lý của bài giảng. Mọi tầng của một storage engine thật đều có: pager, slotted page,
   meta page, free list nằm trong file, checksum, buffer pool Clock.
2. **Bám sát bài giảng, có kiểm chứng tự động**: thuật toán default là đúng B-TREE-INSERT và
   B-TREE-DELETE của bài giảng, và các hình trên slide được phát lại thành test. Demo REPL in cây kèm số
   page sau từng lệnh, nên trước người chấm có thể chạy lại đúng các ví dụ trên slide.
3. **Variant là các núm vặn có thật trong DBMS** (90/10 split cho key tăng dần, lazy delete, redistribute kiểu
   B*-tree, split bottom-up), được so sánh định lượng theo workload, rồi tóm lại thành **bảng quyết
   định** dùng được khi chọn cấu hình cho dự án thật.
4. **Kiểm thử phát hiện lỗi thật**: differential test trên 48 tổ hợp, invariant checker và kiểm tra
   free list đã bắt được các lỗi trong lúc làm, ví dụ một lỗi mất dữ liệu: file 2 page 4 KB mở lại với
   page 8 KB trông giống "file mới 1 page" và có thể bị ghi đè. Lỗi này nay bị chặn bằng kiểm tra meta
   page.
5. **Kiến trúc mở rộng** theo lộ trình RQ3 đến RQ6: mọi cấu trúc cài cùng interface `index.Index`, đăng ký
   theo tên, dùng chung pager, buffer pool và bộ đo. Thêm B+tree (RQ3), extendible hash (RQ4), LSM-tree
   (RQ5) không phải sửa bộ đo, rồi RQ6 so sánh cả bốn trên cùng ma trận workload.

**Hướng phát triển:** nạp hàng loạt (bulk-load) từ dữ liệu đã sắp; key độ dài thay đổi với overflow
page; WAL để phục hồi sau sự cố; và các cấu trúc của RQ3 đến RQ5.

## Phụ lục A. Số liệu RQ2 đầy đủ (trung vị 3 lần lặp)

{{include data/rq2_all.md}}

## Tài liệu tham khảo

1. T. Cormen, C. Leiserson, R. Rivest, C. Stein. *Introduction to Algorithms*, 3rd ed., chương 18 (B-Trees).
2. Bài giảng môn học, *Lecture 6: B-Tree*.
3. A. C. Yao. "On random 2–3 trees." *Acta Informatica* 9, 1978 (fill factor ln 2 ≈ 69%).
4. G. Graefe. "Modern B-Tree Techniques." *Foundations and Trends in Databases* 3(4), 2011.
5. B. Cooper et al. "Benchmarking Cloud Serving Systems with YCSB." *SoCC* 2010.
6. J. Gray et al. "Quickly Generating Billion-Record Synthetic Databases." *SIGMOD* 1994 (bộ sinh Zipf).
7. SQLite, *Database File Format* (slotted page, freelist); PostgreSQL, `src/backend/access/nbtree/README`.

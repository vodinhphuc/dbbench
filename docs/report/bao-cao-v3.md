# B-tree trên đĩa: cài đặt, đo đạc và so sánh với lý thuyết

<p class="center"><b>Báo cáo bài tập lớn môn Cấu trúc dữ liệu và Giải thuật</b><br>
Bộ benchmark <code>dbbench</code>, giai đoạn 1: RQ1 và RQ2 · Mã nguồn: <code>github.com/vodinhphuc/dbbench</code></p>

[TOC]

## I. Bài toán

### 1. Bối cảnh và động lực

Khi xây dựng một hệ thống thật, ta phải chọn cách cơ sở dữ liệu lưu và tìm dữ liệu trên đĩa: B-tree,
B+tree, bảng băm hay LSM-tree. Mỗi cấu trúc mạnh ở một kiểu tải và yếu ở kiểu khác. Độ phức tạp tiệm cận
trong sách chưa đủ để chọn, vì chi phí thật còn phụ thuộc kích thước page, kích thước key và value, thứ tự
insert, tỉ lệ đọc/ghi và độ "nóng" của key.

Sản phẩm của bài tập lớn này là **`dbbench`, một bộ benchmark cho cấu trúc dữ liệu trên đĩa**. Người dùng mô
tả cấu hình và workload; chương trình dựng cấu trúc dữ liệu thật trên file, chạy workload, đếm số page đọc
và ghi, rồi xuất số liệu để so sánh. Giai đoạn 1 đo **B-tree** của bài giảng (Lecture 6 = CLRS chương 18).
Các cấu trúc khác (B+tree, hash, LSM-tree) sẽ dùng lại cùng bộ đo ở giai đoạn sau.

### 2. Phát biểu bài toán

Xây dựng bộ benchmark nhận vào **một cấu hình** (lưu trữ, tùy chọn B-tree, workload) và trả ra **chi phí đo
được**, đủ tin cậy để trả lời hai câu hỏi nghiên cứu:

- **RQ1.** Một B-tree cài trên đĩa thật (page cố định, buffer pool có giới hạn) có hành xử đúng như lý
  thuyết không, về chiều cao, fill factor, số lần split và số page đọc cho một lần tìm?
- **RQ2.** Các **biến thể cài đặt** của cùng một B-tree khác nhau thế nào theo workload, và nên chọn biến
  thể nào cho workload nào?

### 3. Input của bộ benchmark

Input của một lần đo gồm bốn nhóm tham số.

**(a) Lưu trữ và dữ liệu**

| Tham số | Giá trị | Ý nghĩa |
|---|---|---|
| `page_size` | 4096, 8192, 16384 B | kích thước một page, cũng là một node |
| `key_size`, `value_size` | mặc định 16 B và 100 B | cố định trong một file |
| `n_records` (N) | 10⁴ đến 10⁷ | số bản ghi nạp trước khi đo |
| `load_order` | `random`, `sequential` | thứ tự key khi nạp |
| `pool_pct` | mặc định 5 | kích thước buffer pool, tính theo % số page dự kiến |

**(b) Tùy chọn B-tree (`TreeOptions`)**

| Tùy chọn | Mặc định (bài giảng) | Giá trị khác |
|---|---|---|
| `split_timing` | `preemptive` | `on_overflow` |
| `split_ratio` | `even` (50/50) | `skewed_90_10` |
| `overflow` | `split` | `redistribute` |
| `delete` | `preemptive` | `fix_underflow`, `lazy` |
| `node_search` | `binary` | `linear` |

**(c) Workload**

| Mã | Thao tác | Mô phỏng |
|---|---|---|
| W1 | 100% insert, key tăng dần | id tự tăng, dữ liệu theo thời gian |
| W2 | 100% insert, key ngẫu nhiên | khóa dạng UUID |
| W3 | 100% đọc theo key | YCSB-C |
| W4 | 95% đọc, 5% cập nhật | YCSB-B |
| W5 | 50% đọc, 50% cập nhật | YCSB-A |
| W6 | 95% quét ngắn, 5% insert | YCSB-E |
| W7 | 50% insert, 50% delete key đang có | dữ liệu thay đổi liên tục |

YCSB là bộ workload chuẩn để so sánh các hệ lưu trữ key-value. Kèm theo là số thao tác được đo `ops` (M) và phân phối key `distribution`: `uniform` hoặc `zipf` (θ = 0,99, một
số ít key được truy cập rất nhiều).

**(d) Điều khiển phép đo:** `batch_ops` (`Flush` sau mỗi 1000 thao tác ghi), `seed`, số lần lặp `reps`, và
`check` (kiểm tra toàn bộ cây ở cuối lần đo).

Một cấu hình được viết bằng JSON. Ví dụ, đo W1 với biến thể 90/10:

```
{ "engine": "btree", "page_size": 4096, "key_size": 16, "value_size": 100,
  "n_records": 1000000, "load_order": "random",
  "workload": "W1", "distribution": "uniform", "ops": 200000,
  "pool_pct": 5, "batch_ops": 1000, "seed": 2000, "check": true,
  "options": { "split_ratio": "skewed_90_10" } }
```

### 4. Output của bộ benchmark

Mỗi lần đo ghi **một dòng CSV**, gồm cả cấu hình đầu vào lẫn các số đo:

| Nhóm số đo | Cột chính | Dùng cho |
|---|---|---|
| Hình dạng cây sau khi nạp | `height`, `min_degree_t`, `fill_factor`, `splits`, `data_pages` | RQ1 |
| I/O vật lý | `reads_per_op`, `writes_per_op`, `io_per_op` | RQ1, RQ2 |
| Truy cập logic | `fetches_per_op`, `hit_rate` | RQ1, RQ2 |
| Hoạt động của cây khi đo | `end_splits`, `merges`, `borrows`, `redistributions` | RQ2 |
| Thời gian (số liệu phụ) | `ops_per_sec`, `p50_us`, `p99_us` | RQ2 |
| Độ tin cậy | `sanity_ok`, `structure_ok` | kiểm tra phép đo |

Lệnh `bin/bench` cũng in tóm tắt. Đây là kết quả khi chạy cấu hình ở trên (ngắt dòng cho dễ đọc):

```
load 6.2s (L=5 fill=0.690) | W1 984798 ops/s
   reads/op=0.000 writes/op=0.041 hit=0.996 sanity=true
```

Từ nhiều dòng CSV, phần phân tích tạo ra hai loại kết quả: **biểu đồ số đo đặt cạnh cận lý thuyết** (RQ1) và
**bảng quyết định** workload → biến thể nên dùng (RQ2).

### 5. Giả định và ràng buộc

- Key và value có **kích thước cố định** trong một file, nên số key tối đa của một node là hằng số, đúng
  như mô hình lý thuyết.
- Đơn vị chi phí chính là **page I/O**: mỗi lần đọc hoặc ghi một page xuống file. Số này chỉ phụ thuộc
  thuật toán và cấu hình. Thời gian chỉ là số liệu phụ, vì nó thay đổi theo máy.
- Một luồng ghi, không lock. Dữ liệu chỉ bền vững sau `Flush`; không có WAL hay phục hồi sau sự cố.
- Quy mô: N tới 10⁷ bản ghi, file lớn nhất khoảng 2,7 GB. Toàn bộ 268 lần đo mất khoảng 24 phút.
- Máy đo: WSL2 (kernel 6.18) trên Windows, ext4 trong đĩa ảo VHDX, 20 CPU dùng chung với Windows, 31 GiB RAM.

## II. Giải pháp

### 1. Cơ sở lý thuyết: B-tree và các thuật toán

Mục này trình bày B-tree của bài giảng [1, 2], sau đó là thuật toán của các biến thể được so sánh ở RQ2. Mỗi thuật
toán đi kèm chi phí theo số page, vì đó là đại lượng bộ benchmark đo.

#### 1.1. Mô hình chi phí I/O

Đĩa đọc và ghi theo khối cố định (page), và một lần đọc page chậm hơn nhiều so với một phép so sánh trong RAM. Mô hình bộ
nhớ ngoài [8] vì vậy tính chi phí bằng **số khối được chuyển** giữa đĩa và RAM. Cây nhị phân cân bằng với 10⁶ key cao
khoảng 20 mức, tức khoảng 20 lần đọc cho một lần tìm. Nếu mỗi node chứa vài chục key và nằm gọn trong một page thì cây chỉ
còn khoảng 5 mức. Đó là ý tưởng của B-tree [9]: **tăng số con của mỗi node để giảm chiều cao**.

#### 1.2. Định nghĩa B-tree và định lý chiều cao

B-tree với minimum degree t ≥ 2 thỏa các tính chất:

1. Key trong một node xếp tăng dần; mỗi key mang theo value của nó, ở leaf cũng như ở internal node.
2. Internal node có m key thì có m + 1 con. Mọi key trong con thứ i nằm giữa hai key kề con đó ở node cha.
3. Mọi node trừ root có **ít nhất t − 1 key**; mọi node có **nhiều nhất 2t − 1 key** (node đầy).
4. Mọi leaf có cùng độ sâu.

**Định lý chiều cao** [1]. B-tree có n ≥ 1 key và chiều cao h (tính theo số cạnh) thỏa h ≤ log_t((n+1)/2).

*Chứng minh.* Root có ít nhất 1 key nên có ít nhất 2 con. Mỗi node khác có ít nhất t con, nên độ sâu i có ít nhất
2t^(i−1) node, mỗi node ít nhất t − 1 key. Cộng lại: n ≥ 1 + (t − 1)(2 + 2t + … + 2t^(h−1)) = 2t^h − 1. Suy ra điều phải
chứng minh.

Ngược lại, khi mọi node đều đầy thì n = (2t)^(h+1) − 1, nên h không thể nhỏ hơn log_{2t}(n+1) − 1. Chương trình đếm số mức
L = h + 1, do đó:

<p class="center"><b>⌈log_{2t}(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1</b></p>

*Ví dụ.* Với n = 10⁶ và t = 16: log_{2t}(n+1) ≈ 3,99 và log_t((n+1)/2) ≈ 4,73, nên 4 ≤ L ≤ 5.

#### 1.3. Tìm kiếm

Ở mỗi node, tìm vị trí i đầu tiên có key ≥ k. Nếu bằng k thì dừng, kể cả ở internal node. Nếu không, k chỉ có thể nằm trong
con thứ i.

```
SEARCH(k):
  x ← READ(root)
  lặp:
    i ← vị trí đầu tiên trong x có key[i] ≥ k      // binary search
    nếu key[i] = k: trả về value[i]
    nếu x là leaf:  trả về KHÔNG CÓ
    x ← READ(con thứ i của x)
```

**Chi phí:** mỗi mức đọc một node, nên nhiều nhất L page. Số phép so sánh là O(log n) nếu dùng binary search trong node, và
O(t · log_t n) nếu duyệt tuần tự.

#### 1.4. Insert và split

Key mới luôn vào leaf. Khó khăn là leaf có thể đã đầy. Phép **split** xử lý việc này: node y có 2t − 1 key được chia thành
hai node t − 1 key, còn key giữa chuyển lên node cha x.

```
SPLIT-CHILD(x, i):              // y = con thứ i của x, đang đầy; x chưa đầy
  z ← node mới                  // cùng loại với y (leaf hoặc internal)
  chuyển t − 1 key cuối của y (và t con tương ứng) sang z
  chuyển key giữa của y lên x tại vị trí i; con thứ i + 1 của x là z
  WRITE(x), WRITE(y), WRITE(z)
```

<img src="figures/fig_split_child.png" alt="SPLIT-CHILD">
<p class="caption">Hình 1. Split khi insert Q (t = 3): key giữa T lên node cha, nửa phải sang page mới.</p>

Split cần node cha còn chỗ cho key giữa. **One-pass insert** của bài giảng bảo đảm điều đó bằng cách split mọi node đầy gặp
trên đường đi xuống:

```
INSERT(k):
  nếu root đầy: tạo root mới có con duy nhất là root cũ; SPLIT-CHILD(root mới, 0)
  x ← root
  lặp:                                      // bất biến: x không đầy
    i ← vị trí của k trong x
    nếu x là leaf: chèn k vào vị trí i; WRITE(x); dừng
    c ← READ(con thứ i của x)
    nếu c đầy: SPLIT-CHILD(x, i); c ← nửa chứa k
    x ← c
```

**Vì sao đúng.** Node đang đứng không bao giờ đầy, nên lúc nào cũng nhận được key giữa từ con, và không phải quay ngược lên.
Hai node sau split có đúng t − 1 key, vẫn thỏa tính chất 3. Cây chỉ cao thêm khi root bị split, tức mọi leaf cùng sâu thêm
một mức, nên tính chất 4 được giữ.

**Chi phí:** O(log_t n) page. Số lần split tính trung bình rất nhỏ: mỗi split tạo một node mới, và mỗi node trừ root có ít
nhất t − 1 key, nên **số split trên mỗi insert nhỏ hơn 1/(t − 1)**.

#### 1.5. Delete

Delete có vấn đề ngược lại: bỏ một key có thể làm node còn dưới t − 1 key. **One-pass delete** của bài giảng bảo đảm trước khi
đi vào một con thì con đó có **ít nhất t key**, nên bỏ một key vẫn hợp lệ.

```
DELETE(k):
  x ← READ(root)
  lặp:
    nếu x là leaf: xóa k nếu có; dừng                              // case 1
    nếu k là key thứ i của x, với y và z là con hai bên của k:
      nếu y có ≥ t key: thay k trong x bằng predecessor p; k ← p; x ← y       // 2a
      ngược lại nếu z có ≥ t key: thay bằng successor s; k ← s; x ← z         // 2b
      ngược lại: y ← MERGE(y, k, z); x ← y                                    // 2c
    ngược lại, với c là con sẽ đi vào:
      nếu c chỉ có t − 1 key:
        nếu một sibling kề có ≥ t key: BORROW 1 key qua x                     // 3a
        ngược lại: c ← MERGE(c, key ngăn cách, sibling)                       // 3b
      x ← c
    nếu root vừa hết key: con duy nhất của nó thành root mới, L giảm 1
```

| Case | Điều kiện | Xử lý |
|---|---|---|
| 1 | key ở leaf | xóa luôn |
| 2a | key ở internal node, con trái có ≥ t key | thay bằng **predecessor**, xóa nó trong con trái |
| 2b | ngược lại, con phải có ≥ t key | thay bằng **successor**, xóa nó trong con phải |
| 2c | cả hai con có t − 1 key | **merge** con trái + key + con phải, giải phóng 1 page |
| 3a | con sắp đi vào có t − 1 key, sibling kề có ≥ t key | **borrow** 1 key qua cha |
| 3b | con và các sibling kề đều có t − 1 key | **merge** với một sibling |

**Vì sao đúng.** Merge gộp (t − 1) + 1 + (t − 1) = 2t − 1 key, vừa đúng một node đầy, nên luôn đủ chỗ. Borrow chuyển key
của sibling lên cha và key của cha xuống con, nên thứ tự key không đổi. Cây chỉ thấp đi ở root, nên mọi leaf vẫn cùng độ sâu.

**Chi phí:** O(log_t n) page; mỗi mức đọc thêm nhiều nhất hai sibling. Phụ lục A vẽ từng bước insert và delete trên ví dụ của
bài giảng.

#### 1.6. Duyệt theo khoảng

Key nằm ở cả internal node, nên duyệt theo thứ tự là đi in-order: con 0, key 0, con 1, key 1, …, con cuối. `SCAN(a, b)` đi
xuống tới vị trí đầu tiên ≥ a, rồi duyệt tiếp cho tới khi gặp key ≥ b. Chương trình giữ đường đi từ root trong một
stack, tối đa L node. **Chi phí:** O(log_t n + r/t) page khi trả về r bản ghi.

#### 1.7. Thuật toán của các biến thể

Các biến thể giữ nguyên thứ tự key và độ sâu bằng nhau của leaf, chỉ đổi **khi nào** và **cách nào** cân bằng lại node.

<img src="figures/fig_variants.png" alt="Bốn cách xử lý một node đầy">
<p class="caption">Hình 2. Cùng insert key 20 vào một leaf đầy (t = 5, tối đa 9 key): bốn cách xử lý. Viền cam: node thay đổi.</p>

**Split on overflow (bottom-up insert).** Insert vào leaf trước, chỉ split khi node thật sự tràn (2t key), rồi mang key giữa
ngược lên theo đường đã đi:

```
INSERT-BOTTOM-UP(k):
  đi xuống leaf, ghi lại đường đi; chèn k vào leaf
  x ← leaf
  khi x có 2t key:
    split x thành t key | key giữa | t − 1 key
    nếu x là root: tạo root mới chứa key giữa; dừng
    x ← cha của x; chèn key giữa vào x
```

Khác với one-pass, nó không split node chưa cần split. Đổi lại phải nhớ đường đi và có thể quay lên tới root.

**90/10 split.** Khi key tăng dần, node bị split luôn là node phải nhất, và nửa trái không bao giờ nhận thêm key. Chia đôi vì
vậy để lại các node đầy một nửa. Biến thể này để lại s = ⌈0,9 (2t − 1)⌉ − 1 key (tối đa 2t − 3) ở node trái, chỉ khi node nằm trên nhánh
phải nhất và key mới lớn hơn mọi key trong node; các trường hợp khác vẫn chia đôi. Đổi lại, node phải nhất của mỗi mức được phép có ít hơn t − 1 key.

**Redistribute before split.** Gặp con đầy, thử đẩy một key sang sibling trái rồi sibling phải qua node cha (phép xoay giống case 3a,
ngược chiều). Cả hai sibling đều đầy mới split. Cây đầy hơn, nhưng mỗi lần thử phải đọc sibling, và mỗi lần chuyển phải ghi ba node.

**Delete fix underflow (bottom-up delete).** Xóa ở leaf trước (key ở internal node được thay bằng predecessor), rồi đi ngược
lên: node nào còn dưới t − 1 key thì borrow, không được thì merge. **Lazy delete** dùng cùng thuật toán với ngưỡng 1 key: chỉ
sửa khi node rỗng. Nó bỏ tính chất "ít nhất t − 1 key", nên cận trên của chiều cao không còn được bảo đảm.

**Linear node search.** Thay binary search trong node bằng duyệt tuần tự. Đường đi không đổi nên số page không đổi.

#### 1.8. Fill factor

Fill factor là tỉ lệ chỗ chứa key được dùng: n / (số node × (2t − 1)). Nó quyết định số page của cây, và do đó ảnh hưởng tới
chiều cao và hiệu quả của buffer pool.

- **Key ngẫu nhiên:** tiến tới ln 2 ≈ 0,693 (Yao [3]).
- **Key tăng dần, chia đôi:** mỗi node bị bỏ lại với t − 1 key, nên fill factor là (t − 1)/(2t − 1), và số split mỗi insert
  gần chạm cận 1/(t − 1).
- **Key tăng dần, 90/10:** mỗi node bị bỏ lại với s key, nên fill factor là s/(2t − 1), và số split mỗi insert khoảng 1/s.
  Với t = 16 thì s = 27: fill factor 0,87 thay vì 0,48, và số split giảm 1 − 15/27 ≈ 44%.

#### 1.9. Tổng hợp độ phức tạp

| Thao tác | Số page | Phép so sánh key |
|---|---|---|
| Search | nhiều nhất L = O(log_t n) | O(log n) |
| Insert | O(log_t n), trung bình dưới 1/(t − 1) split | O(log n) |
| Delete | O(log_t n) | O(log n) |
| Scan r bản ghi | O(log_t n + r/t) | O(log n + r) |
| Bộ nhớ trên đĩa | O(n/t) page | |

Bảng tính cho binary search trong node. Insert và delete còn dịch chuyển dữ liệu trong node, O(t) mỗi node bị sửa. Từ các thuật
toán trên có thể dự đoán trước kết quả RQ2:

| Biến thể | Dự đoán từ thuật toán |
|---|---|
| split on overflow | gần mặc định: node đầy sớm muộn cũng split |
| 90/10 split | giảm khoảng 44% số split khi key tăng dần, không đổi khi ngẫu nhiên |
| redistribute | ít page hơn nên đọc rẻ hơn; insert ngẫu nhiên đắt hơn |
| delete fix underflow, lazy | chỉ khác khi có delete; lazy ít borrow và merge nhất |
| linear node search | số page giữ nguyên, tốn CPU hơn |

### 2. Kiến trúc bộ benchmark

Chương trình chia tầng, mỗi tầng chỉ gọi tầng ngay dưới:

| Tầng | Nhiệm vụ |
|---|---|
| `cmd/runall` | đọc file thí nghiệm, sinh mọi tổ hợp cấu hình, gọi `cmd/bench` cho từng cấu hình |
| `bench/runner` | thực hiện một lần đo từ đầu đến cuối, ghi một dòng CSV |
| `bench/workload` | sinh thứ tự nạp và dòng thao tác theo workload, phân phối và seed |
| `index` | interface chung `Get`, `Put`, `Delete`, `Scan`, `Flush`, `Stats`, `IO`, `Check` |
| `btree` | cấu trúc được đo, nhận `TreeOptions` |
| `storage/bufferpool` | giữ một số page trong RAM, đếm **fetch**, hit, miss |
| `storage/pager` | đọc và ghi page trên file, đếm **read**, **write** |
| `storage/page` | định dạng byte bên trong một page |

<img src="figures/fig_bench_arch.png" alt="Kiến trúc bộ benchmark dbbench">
<p class="caption">Hình 3. Kiến trúc dbbench. Cấu hình đi từ trên xuống; bộ đếm I/O đi ngược lên thành output.</p>

Điểm mấu chốt là interface **`index.Index`**. Bộ đo chỉ biết interface này, không biết bên dưới là B-tree. Vì vậy
đổi biến thể, hay sau này đổi sang B+tree, không phải sửa bộ đo.

### 3. Quy trình một lần đo

<img src="figures/fig_bench_run.png" alt="Quy trình một lần đo">
<p class="caption">Hình 4. Quy trình một lần đo. Bộ đếm được chụp trước và sau mỗi pha, chi phí là hiệu của hai lần chụp.</p>

1. **Nạp.** Mở file mới với cấu hình đã cho, insert N bản ghi theo `load_order`, rồi `Flush`. Ghi lại hình
   dạng cây: chiều cao, fill factor, số lần split. Đây là số liệu chính của RQ1.
2. **Mở lại.** Đóng rồi mở lại file để **buffer pool rỗng** ("cache lạnh"). Nếu không, số page đọc sẽ thấp
   giả tạo vì các page vừa nạp còn trong RAM.
3. **Đo.** Chạy M thao tác do workload sinh ra, `Flush` sau mỗi 1000 thao tác ghi và một lần ở cuối, để page
   đã sửa được tính vào chi phí ghi.
4. **Kiểm tra.** Đối chiếu bộ đếm (hit + miss + page mới = fetch; với W3 số page đọc mỗi lookup không quá L), rồi
   `Check()` duyệt toàn cây.
5. **Xuất.** Ghi một dòng CSV và xóa file dữ liệu.

**Chạy cả ma trận.** `cmd/runall` nhân các trục trong file thí nghiệm thành danh sách cấu hình. Mỗi cấu hình
chạy trong **một process riêng** để bộ nhớ luôn sạch, theo **thứ tự xáo trộn** để máy nhanh chậm theo thời
gian không trùng với một biến nào. Nếu bị dừng giữa chừng, lần chạy sau bỏ qua cấu hình đã có trong CSV.

**Kích thước buffer pool** được tính trước khi nạp, theo số page dự kiến ở cuối lần đo:

<p class="center"><b>frames = max(16, ⌈5% × (N + M) / (0,69 × (2t − 1))⌉)</b></p>

Với N lớn, pool xấp xỉ 5% số page thật (5,0% đến 6,0% khi nạp ngẫu nhiên N ≥ 10⁶). Với N nhỏ, M chiếm phần
lớn trong N + M nên tỉ lệ cao hơn nhiều: khoảng 10% ở N = 10⁵ và khoảng 55% ở N = 10⁴ (nạp ngẫu nhiên).
Vì vậy số page đọc ở N nhỏ không đại diện cho pool 5%; các kết luận về số page đọc dựa vào N ≥ 10⁶.

### 4. Giải pháp cho RQ1: B-tree trên đĩa và khung so sánh lý thuyết

#### 4.1. Từ cây trong RAM đến cây trên đĩa

Mã giả ở mục II.1 coi node là một đối tượng có sẵn trong bộ nhớ. Khi cây nằm trên đĩa, năm giả định ngầm không còn đúng, và
mỗi tầng lưu trữ giải quyết một phần:

| Cây trong RAM | Cây trên đĩa | Tầng phụ trách |
|---|---|---|
| con trỏ tới node | **số page**, đổi ra vị trí byte trong file | `storage/pager` |
| cấp phát và thu hồi node | `Alloc`, `Free` với **free list** | `storage/pager` |
| node là mảng key co giãn | page kích thước cố định, bố cục **slotted page** | `storage/page` |
| truy cập node nào cũng nhanh như nhau | **buffer pool** giữ các page hay dùng trong RAM | `storage/bufferpool` |
| dữ liệu mất khi chương trình dừng | **meta page**, `Flush`, checksum | cả ba tầng và `btree` |

Quy tắc chung: **một node là một page**, và cây không bao giờ tự đọc file: mọi truy cập tới node đều đi qua buffer
pool rồi pager. Nhờ vậy bộ đếm I/O không bỏ sót lần đọc, ghi nào.

#### 4.2. File và pager

**Đánh địa chỉ.** File là dãy page kích thước P. Page số `id` nằm ở byte `id × P`, nên đọc một node chỉ cần một phép nhân và một lệnh
đọc P byte tại vị trí đó (`ReadAt`), không phải tìm trong file. `ReadPage` và `WritePage` luôn đọc, ghi trọn một page, từ
chối số page ngoài file, và là **nơi duy nhất tăng bộ đếm read, write**; lệnh thất bại không được đếm.

**Mở file.** `Open` chỉ nhận P là 4096, 8192 hoặc 16384, và từ chối file có độ dài không chia hết cho P (file bị cắt giữa chừng,
hoặc mở sai kích thước page).

**Cấp và thu hồi page.** Split cần page mới; merge bỏ đi một page. Nếu chỉ nới file thì chỗ trống do merge để lại sẽ mất. Pager
vì vậy nối các page trống thành một **free list** hoạt động như ngăn xếp, và dùng chính page trống để lưu con trỏ, nên
không tốn thêm chỗ:

```
FREE(id):                           // merge xong, node id không còn dùng
  ghi vào page id: loại = trống, next = head
  head ← id

ALLOC():                            // split cần một node mới
  nếu head ≠ 0:                     // còn page trống: lấy ở đỉnh ngăn xếp
    id ← head;  head ← next lưu trong page id;  trả về id
  nới file thêm một page;  trả về số page mới
```

<img src="figures/fig_file.png" alt="File gồm các page và free list">
<p class="caption">Hình 5. File là dãy page. Các page trống nối thành một ngăn xếp (free list) và được dùng lại trước khi nới file.</p>

`head = 0` nghĩa là danh sách rỗng. Dùng được số 0 vì page 0 luôn là meta page, không bao giờ được cấp hay thu hồi. Cả hai thao tác tốn
nhiều nhất một lần đọc hoặc ghi page, không phụ thuộc số page trống.

**Meta page (page 0)** là điểm vào của file. Mở lại file chỉ cần đọc page này là biết root ở đâu:

| Nhóm | Trường | Để làm gì |
|---|---|---|
| Nhận dạng | chuỗi `BTDB`, phiên bản, loại cấu trúc | từ chối file không phải của chương trình |
| Cấu hình | page size, key size, value size, mã băm tùy chọn | từ chối mở với cấu hình khác lúc tạo |
| Cây | số page của root, số mức L, số bản ghi | bắt đầu tìm từ đâu |
| Free list | `head`, số page trống | tiếp tục dùng lại page trống |

#### 4.3. Bên trong một page: slotted page

Một node phải giữ key **có thứ tự** để binary search, nhưng dời cả bản ghi 124 byte mỗi lần insert thì đắt. Slotted page tách hai
việc đó: bản ghi (cell) nằm yên tại chỗ, còn **mảng slot** 2 byte mỗi phần tử giữ thứ tự.

<img src="figures/fig_slotted.png" alt="Slotted page">
<p class="caption">Hình 6. Slotted page, số liệu của một leaf thật (page 4 KB, key 16 B, value 100 B, 23 cell).</p>

- **Header 40 byte** mô tả page (bảng dưới).
- **Slot thứ i** là vị trí byte của cell có key nhỏ thứ i. Mảng slot mọc từ trái sang.
- **Cell** gồm con trái (8 byte) | key | value, mọc từ cuối page ngược lại. Node có m key cần m + 1 con; con cuối cùng nằm ở
  trường `aux1` của header. Ở leaf mọi con trỏ bằng 0.

Dưới đây là các byte thật của một leaf (page 32229 trong cây 10⁶ bản ghi). Số nhiều byte ghi theo little-endian; riêng key ghi
big-endian, để so sánh từng byte cũng là so sánh theo giá trị số.

| Byte | Trường | Byte trong file | Giá trị |
|---|---|---|---|
| 0 | loại page | `02` | node B-tree |
| 1 | cờ | `01` | là leaf |
| 2–3 | số cell | `17 00` | 23 |
| 4–5 | `free_start` | `56 00` | 86 = 40 + 23 × 2 |
| 6–7 | `free_end` | `dc 04` | 1244 = 4096 − 23 × 124 |
| 8–15 | số page | `e5 7d 00 …` | 32229 |
| 16–23 | `aux1`, con phải nhất | `00 …` | 0 vì là leaf |
| 32–35 | checksum CRC32C | `ae 6c 48 32` | tính trên cả page |
| 36–37 | `frag_bytes` | `00 00` | không có lỗ hổng |
| 38–39 | kích thước cell | `7c 00` | 124 = 8 + 16 + 100 |
| 40–41 | slot 0 | `84 0f` | cell có key nhỏ nhất ở byte 3972 |

**Ba thao tác trên page:**

<img src="figures/fig_slot_ops.png" alt="Insert, delete và compact trong một slotted page">
<p class="caption">Hình 7. Insert, delete và compact trên một page. Số trong slot là vị trí byte của cell; màu cam là phần vừa thay đổi.</p>

- **Insert** ghi cell mới vào sát `free_end`, rồi dịch các slot phía sau sang phải 2 byte để chèn slot mới. Với leaf 23 cell ở trên,
  insert vào đầu node chỉ dịch 46 byte slot thay vì 2852 byte cell.
- **Delete** chỉ bỏ slot. Cell cũ trở thành lỗ hổng, được cộng vào `frag_bytes`.
- **Compact** dồn các cell lại khi tổng chỗ trống đủ nhưng không liền nhau. Nó chỉ chạy khi insert cần, nên phần lớn insert không
  phải trả chi phí này.

**Từ bố cục suy ra minimum degree t.** Mỗi key tốn k + v byte, cộng 8 byte con trỏ con và 2 byte slot; header chiếm 40 byte:

<p class="center"><b>K = ⌊(P − 40) / (k + v + 10)⌋,   t = ⌊(K + 1) / 2⌋,   node chứa tối đa 2t − 1 key</b></p>

Với P = 4096, k = 16, v = 100 thì K = 32 và t = 16. Đây là cầu nối giữa benchmark và lý thuyết: người dùng
chọn kích thước page, key, value; chương trình tính ra t để áp dụng định lý.

#### 4.4. Buffer pool

Buffer pool là một số cố định **frame** trong RAM, mỗi frame giữ được một page, cùng một bảng tra từ số page sang frame. Mỗi frame có ba
trạng thái: **pin** (số nơi đang dùng, lớn hơn 0 thì không được thay), **dirty** (nội dung khác trên đĩa), và **ref** (vừa được dùng).

```
FETCH(id):
  nếu id có trong bảng:                       // hit: không đọc đĩa
    pin++; ref ← 1; trả về frame
  f ← VICTIM()                                // miss
  đọc page id từ file vào f; kiểm checksum    // tăng bộ đếm read
  pin ← 1; ref ← 1; trả về f

VICTIM():                                     // thuật toán Clock
  lặp, với f là frame dưới kim, rồi kim tiến một bước:
    nếu f trống: trả về f
    nếu pin > 0: bỏ qua
    nếu ref = 1: ref ← 0; bỏ qua              // cho cơ hội thứ hai
    nếu dirty: tính checksum, ghi f xuống file
    trả về f
```

Clock xấp xỉ LRU nhưng rẻ hơn: mỗi lần hit chỉ đặt một bit, không phải sắp lại danh sách. Page được dùng thường xuyên, như root, luôn có
ref = 1 khi kim quét tới nên hầu như không bị thay.

Cây dùng buffer pool theo hai quy tắc: node nào đã đọc thì phải trả lại đúng một lần (`Unpin`), và node nào bị sửa thì phải đánh dấu
dirty. Cây chỉ pin vài page cùng lúc khi tìm, insert và delete, nên vẫn chạy đúng với pool chỉ 8 frame (có test riêng).

Từ đây có **hai con số khác nhau** cho mỗi thao tác:

- **Fetch** (I/O logic): số node chạm vào. Đây là đại lượng lý thuyết nói tới.
- **Read** (I/O vật lý): số lần thật sự đọc file, chỉ xảy ra khi miss.

#### 4.5. Theo dấu một lần tìm và một lần insert

Ví dụ lấy từ file thật: N = 10⁶ nạp ngẫu nhiên, page 4 KB, pool 2572 frame, sau 100.000 lookup để pool đã có dữ liệu. Tìm key của bản ghi số
654.321:

| Node | Page | Vị trí trong file (id × 4096) | Số key | Đi vào con | Buffer pool |
|---|---|---|---|---|---|
| mức 1 (root) | 14145 | 57.937.920 | 3 | 2 | hit |
| mức 2 | 14146 | 57.942.016 | 30 | 22 | hit |
| mức 3 | 40945 | 167.710.720 | 15 | 2 | hit |
| mức 4 | 18477 | 75.681.792 | 22 | 1 | hit |
| mức 5 (leaf) | 35343 | 144.764.928 | 21 | thấy ở slot 6 | **miss, đọc file** |

Lần tìm này tốn **5 fetch nhưng chỉ 1 read**. Ngay sau khi mở file, khi pool còn rỗng, một lần tìm tới leaf tốn đủ 5 read. Số node ở mỗi mức
cho thấy lý do:

| Mức | 1 | 2 | 3 | 4 | 5 (leaf) |
|---|---|---|---|---|---|
| Số page | 1 | 4 | 112 | 2043 | 44.745 |

Bốn mức trên cộng lại chỉ 2160 page, ít hơn số frame, còn leaf chiếm hơn 95% số page. Vì vậy phần lớn lần đọc đĩa rơi vào leaf.

**Insert** một key mới vào cùng cây, khi leaf còn chỗ:

1. Đi từ root xuống để kiểm tra key đã có chưa: 5 fetch, 1 read (leaf).
2. Đi xuống lần nữa để insert: 5 fetch, đều hit. Cell được ghi vào page trong RAM, page được đánh dấu dirty. **Chưa có lần ghi đĩa nào.**
3. Khi `Flush`: ghi leaf đó và meta page, rồi gọi `fsync` một lần. Tổng cộng 2 write.

Bộ benchmark gọi `Flush` sau mỗi 1000 thao tác ghi, nên một page bị sửa nhiều lần giữa hai lần `Flush` có thể chỉ phải ghi một lần. Đó là lý do W1 chỉ
tốn 0,071 write mỗi insert.

#### 4.6. Ghi bền vững và phát hiện lỗi

**Thứ tự ghi.** `Flush` ghi mọi page dirty, rồi meta page, rồi `fsync`. Sau khi `Flush` thành công, dữ liệu còn nguyên khi đóng và mở lại file.

**Checksum.** Mỗi page có CRC32C, được tính ngay trước khi ghi và kiểm tra ngay sau khi đọc. Page bị hỏng trên đĩa bị phát hiện khi đọc lên,
thay vì trở thành kết quả sai. Page đang nằm trong free list không có checksum, vì nội dung của nó không còn dùng.

**Giới hạn.** Page được ghi đè tại chỗ và không có WAL. Nếu mất điện giữa lúc `Flush`, file có thể gồm một phần page mới và một phần page cũ.
Checksum phát hiện được một page ghi dở, nhưng không phát hiện được hai page lệch phiên bản và không khôi phục được dữ liệu.

#### 4.7. Từ thuật toán đến chương trình

Cấu hình mặc định cài đúng thuật toán của bài giảng (mục II.1), để số đo so được với lý thuyết. Thao tác đĩa trong mã
giả tương ứng với buffer pool: READ là `Fetch`, WRITE là `MarkDirty` (page được ghi khi `Flush` hoặc khi bị thay khỏi RAM).

| Mã giả | Hàm trong gói `btree` |
|---|---|
| SEARCH | `Get`; vị trí trong node: `search` |
| INSERT, SPLIT-CHILD | `insertPreemptive`, `splitChild` |
| DELETE; BORROW; MERGE | `deletePreemptive`; `rotateLeft`, `rotateRight`; `merge` |
| INSERT-BOTTOM-UP | `insertBottomUp` |
| SCAN | `Scan` |

Có một điểm khác mã giả. `Put` phải ghi đè nếu key đã có, và ghi đè không được làm split node nào. Vì vậy `Put` mặc định **tìm
key trước, rồi mới insert**, tức đi xuống hai lượt: ở W2 mỗi insert chạm khoảng 10 node trên cây 5 mức. Bản
bottom-up biết key có hay không trước khi split nên chỉ đi một lượt, khoảng 5 node. Lượt thứ hai gần như luôn trúng buffer pool,
nên số page đọc từ đĩa của hai bản gần bằng nhau.

#### 4.8. Xử lý tùy chọn do benchmark đẩy xuống

Tùy chọn đi qua các tầng dưới dạng **cặp tên và giá trị kiểu chuỗi**, nên các tầng của bộ đo không cần hiểu ý
nghĩa của chúng:

1. File JSON ghi `"options": {"split_ratio": "skewed_90_10"}`. `runner` chép nguyên vào `index.Config`.
2. `btree` đổi chuỗi thành `TreeOptions` bằng `ParseTreeOptions`. Tên hay giá trị lạ, hoặc tổ hợp không hỗ
   trợ (`redistribute` với `on_overflow`), bị **báo lỗi ngay**, nên gõ sai không thể âm thầm thành cấu hình mặc
   định.
3. Mã băm của `TreeOptions` được lưu trong meta page. Mở lại file với tùy chọn khác sẽ bị từ chối.
4. Khi chạy, mỗi tùy chọn chỉ tác động ở **một điểm rẽ nhánh** trong thuật toán:

| Tùy chọn | Điểm rẽ nhánh | Khi đổi giá trị |
|---|---|---|
| `split_timing` | `Put` | gọi `insertBottomUp` thay cho `insertPreemptive` |
| `split_ratio` | `splitIndex` | chọn key lên cha ở vị trí ~90% thay vì chính giữa |
| `overflow` | trước `splitChild` | thử `redistribute` trước, không được mới split |
| `delete` | `Delete` | gọi `deleteBottomUp` với ngưỡng t − 1 hoặc 1 key |
| `node_search` | `search` | duyệt tuần tự thay vì binary search |

Các phần còn lại (page, buffer pool, pager, bộ đếm) giống hệt nhau. Nhờ vậy chênh lệch số đo giữa hai biến
thể là do chính tùy chọn đó.

#### 4.9. Khung lý thuyết và cách so sánh

Chương trình tính t từ cấu hình (mục 4.3), rồi tính hai cận của số mức L theo định lý ở mục II.1.2:

<p class="center"><b>⌈log_{2t}(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1</b></p>

Mỗi dự đoán của lý thuyết được ghép với một cột trong CSV:

| Đại lượng | Lý thuyết dự đoán | Cột số đo | Coi là khớp khi |
|---|---|---|---|
| Chiều cao L | nằm trong hai cận ở trên | `height` | nằm trong cận |
| Fill factor, key ngẫu nhiên | ln 2 ≈ 0,693 (Yao, 1978) | `fill_factor` | xấp xỉ 0,693 |
| Fill factor, key tăng dần | (t − 1)/(2t − 1), khoảng 0,5 | `fill_factor` | xấp xỉ giá trị này |
| Số lần split mỗi insert | nhỏ hơn 1/(t − 1) | `splits` / N | không vượt cận |
| Số node mỗi lookup | không quá L | `fetches_per_op` | không quá L |
| Số page đọc mỗi lookup | không quá số fetch | `reads_per_op` | không quá L |

#### 4.10. Ma trận thí nghiệm RQ1

| Nhóm | Thay đổi | Giữ nguyên | Số lần đo |
|---|---|---|---|
| Theo N | N ∈ {10⁴, 10⁵, 10⁶, 10⁷} × page {4, 8, 16 KB} × 2 thứ tự nạp | key 16 B, value 100 B | 24 ô × 3 = 72 |
| Theo value | value ∈ {16, 100, 500} B | N = 10⁶, page 4 KB, key 16 B | 3 × 3 = 9 |
| Theo key | key ∈ {8, 16, 64} B | N = 10⁶, page 4 KB, value 100 B | 3 × 3 = 9 |

Tất cả dùng `TreeOptions` mặc định. Sau khi nạp, mỗi lần đo chạy M = 100.000 lookup (W3, uniform).

### 5. Giải pháp cho RQ2: so sánh các biến thể theo workload

#### 5.1. Các biến thể được so sánh

Mỗi biến thể là một tinh chỉnh trong các DBMS. Giá trị mặc định là thuật toán của bài giảng. Mỗi lần **chỉ đổi
một tùy chọn** so với mặc định, nên biết chắc tùy chọn nào gây ra khác biệt. Tổng cộng có 7 cấu hình: mặc định và
6 biến thể. Thuật toán của từng biến thể ở mục II.1.7.

| Biến thể | Ý tưởng |
|---|---|
| **split on overflow** (bottom-up) | insert vào leaf trước, chỉ split node thật sự tràn rồi đi ngược lên |
| **90/10 split** | khi key mới lớn hơn mọi key ở nhánh phải nhất, node trái giữ ~90% (PostgreSQL, InnoDB có tối ưu tương tự) |
| **redistribute before split** | node đầy đẩy 1 key sang sibling còn chỗ thay vì split (ý tưởng B*-tree) |
| **delete: fix underflow** (bottom-up) | delete trước, sửa node thiếu key khi đi ngược lên |
| **lazy delete** | chỉ cân bằng lại khi node rỗng hẳn |
| **linear node search** | duyệt tuần tự trong node, O(K) thay vì O(log K) phép so sánh |

#### 5.2. Cách sinh workload

- **Key.** Bản ghi thứ i có key i × 65536, tức giữa hai key liền nhau luôn có khoảng trống. W2 và W7 insert
  vào các khoảng trống đó, nên key mới rơi vào vị trí ngẫu nhiên trong cây. W1 luôn insert key lớn hơn mọi key đã có.
- **Phân phối.** `uniform` chọn đều. `zipf` chọn theo độ phổ biến, các key nóng được rải khắp không gian key.
- **W7** nhớ danh sách key đang sống, nên delete luôn trúng key có thật và kích thước cây gần như không đổi.
- **Lặp lại được.** Cùng seed thì sinh ra đúng cùng dòng thao tác. Mọi biến thể dùng **chung bộ seed**, nên chúng
  nhận đúng cùng thứ tự nạp và cùng thao tác.

#### 5.3. Ma trận thí nghiệm RQ2

Năm workload được chọn, mỗi workload làm lộ ra tác động của một nhóm tùy chọn:

| Workload | Phân phối | Muốn quan sát |
|---|---|---|
| W1 | uniform | tác động của tỉ lệ split khi key tăng dần |
| W2 | uniform | chi phí split và redistribute khi insert ngẫu nhiên |
| W3 | uniform, zipf | cây đầy hơn thì đọc có rẻ hơn không |
| W5 | uniform, zipf | chi phí đọc và ghi khi cập nhật, hình dạng cây không đổi |
| W7 | uniform, zipf | tác động của chiến lược delete |

Đây là 8 ô workload. Ma trận gồm 7 cấu hình × 8 ô × 3 lần lặp = 168 lần đo, cộng 10 lần chạy lại một cấu hình
để đo mức nhiễu, tổng cộng **178 lần đo**. Mọi ô giữ nguyên N = 10⁶ nạp ngẫu nhiên, M = 200.000, page 4 KB, key 16 B,
value 100 B. Biến thể được áp dụng **cả khi nạp**, nên cây được xây theo đúng biến thể đó. W4 và W6 đã được bộ
benchmark hỗ trợ nhưng chưa nằm trong ma trận này.

#### 5.4. Tiêu chí so sánh và lựa chọn

1. Với mỗi ô và mỗi biến thể, lấy **trung vị** I/O mỗi thao tác (đọc + ghi) của 3 lần lặp.
2. Biến thể có I/O thấp nhất được ưu tiên.
3. Những biến thể có I/O không quá 5% so với mức thấp nhất được coi là **ngang nhau**; khi đó chọn biến thể có
   throughput cao hơn.

Kết quả của mỗi ô là một dòng trong bảng quyết định ở mục III.3.

## III. Chương trình và đánh giá

### 1. Chương trình và kiểm chứng

**Kiểm chứng tính đúng:**

- Các ví dụ của bài giảng (slide 30 đến 33, 45 đến 49) được phát lại **từng bước**, so từng node (Phụ lục A).
- **`Check()`** duyệt toàn cây, kiểm 5 tính chất của B-tree, số bản ghi, không còn page bị pin và không rò rỉ page.
  Cả 268 lần đo đều đạt.
- **Differential test:** 20.000 thao tác ngẫu nhiên chạy song song trên cây và trên một `map` của Go, so mọi kết
  quả, cho **tất cả 36 tổ hợp hợp lệ của `TreeOptions`** ở t = 2 và t = 3 (72 test con), cộng 200.000 thao tác ở
  sức chứa thật (t = 16).

**Mã nguồn** viết bằng Go 1.27, chỉ dùng thư viện chuẩn; biểu đồ bằng Python (pandas, matplotlib).

| Gói | Vai trò | Dòng code | Hàm test |
|---|---|---|---|
| `cmd/bench`, `cmd/runall` | chạy một lần đo, chạy cả ma trận | 239 | |
| `bench/runner`, `bench/workload` | quy trình đo, sinh workload | 559 | 5 |
| `index` | interface chung | 99 | |
| `btree` | B-tree, các biến thể, `Check()` | 1666 | 18 |
| `storage/bufferpool` | Clock, pin, dirty page, checksum | 226 | 7 |
| `storage/pager` | file page, free list, đếm I/O | 265 | 15 |
| `storage/page` | slotted page, meta page, công thức sức chứa | 385 | 12 |
| `cmd/repl`, `cmd/web` | công cụ phụ để quan sát cây | 780 | |

### 2. RQ1: B-tree có hành xử đúng như lý thuyết không?

**Trả lời: có, ở mọi đại lượng được so sánh.** Các con số là trung vị 3 lần lặp.

{{include data/rq1_nsweep.md}}

<img src="figures/rq1_height.png" alt="Chiều cao đo được so với cận lý thuyết">
<p class="caption">Hình 8. Chiều cao đo được so với cận của định lý (nạp ngẫu nhiên).</p>

**(a) Chiều cao: 24/24 ô nằm trong cận của định lý.** Với page 4 KB (t = 16), nạp ngẫu nhiên, L tăng 3 → 4 → 5 → 6
khi N tăng 10 lần mỗi bước, đúng dạng logarit. Page lớn hơn làm t tăng nên cây thấp hơn: ở N = 10⁷, L = 6 / 5 / 4
với page 4 / 8 / 16 KB. Ở cả 24 ô, hai cận chỉ cách nhau tối đa một mức, nên định lý dự đoán chiều cao rất sát.

<img src="figures/rq1_fill.png" alt="Fill factor theo thứ tự nạp">
<p class="caption">Hình 9. Fill factor sau khi nạp 10⁷ bản ghi, so với ln 2 và 50%.</p>

**(b) Fill factor khớp giá trị dự đoán.** Key ngẫu nhiên: 0,685 đến 0,702, sát ln 2 ≈ 0,693. Ngoại lệ là ô nhỏ nhất
(page 16 KB, N = 10⁴) với 0,657, vì cây chỉ có 118 page. Key tăng dần: 0,484 / 0,492 / 0,496 với t = 16 / 32 / 65 ở
N ≥ 10⁵, trùng với (t − 1)/(2t − 1).

<img src="figures/rq1_splits.png" alt="Số lần split trên mỗi lần insert">
<p class="caption">Hình 10. Số lần split trên mỗi lần insert so với cận 1/(t − 1).</p>

**(c) Số lần split không vượt cận 1/(t − 1).** Key ngẫu nhiên: 0,047 với t = 16 (cận 0,067). Key tăng dần **gần
như chạm cận** (0,067 / 0,032 / 0,016), vì mỗi node mới chỉ nhận thêm đủ key để đầy rồi lại split. Đây là trường
hợp xấu nhất mà lý thuyết mô tả.

<img src="figures/rq1_reads_per_lookup.png" alt="Số page đọc mỗi lookup">
<p class="caption">Hình 11. Số page đọc từ đĩa mỗi lookup (nạp ngẫu nhiên), so với cận trên L. Pool chỉ xấp xỉ 5% khi N ≥ 10⁶.</p>

**(d) Số page đọc mỗi lookup thấp hơn L nhiều.** Ở N = 10⁶, page 4 KB, mỗi lookup chạm 4,95 node (≤ L = 5), nhưng chỉ
đọc **1,43 page** từ đĩa. Root và các mức trên có ít page và được mọi lookup chạm vào, nên thường nằm sẵn trong buffer
pool; phần phải đọc chủ yếu là leaf và một phần mức ngay trên leaf. Cây nạp tăng dần đọc nhiều hơn (1,67) vì node
chỉ đầy ~50%, cây có nhiều page hơn nên pool che được ít hơn.

**(e) Kích thước key và value** tác động đúng theo công thức K (N = 10⁶, page 4 KB):

{{include data/rq1_keyvalue.md}}

Value 500 B chỉ còn K = 7 (t = 4), cây cao 9 mức và mỗi lookup đọc 2,34 page. Value 16 B cho K = 96, cây 4 mức, chỉ
1,09 page. Hệ quả thiết kế: **không nên để value lớn nằm trong node**.

### 3. RQ2: Biến thể nào tốt cho workload nào?

**Trả lời: không có biến thể nào tốt nhất cho mọi workload.**

<img src="figures/rq2_io_per_op.png" alt="I/O mỗi thao tác theo biến thể">
<p class="caption">Hình 12. I/O mỗi thao tác của 7 cấu hình trên 8 ô workload. Cam: biến thể được chọn theo tiêu chí ở mục II.5.4 (trong hình và bảng ghi là §6.4, theo tài liệu đặc tả).</p>

**Bảng quyết định:**

{{include data/rq2_decision.md}}

1. **90/10 split: chọn cho key tăng dần (W1), giảm 42% I/O** (0,041 so với 0,071), sát mức 44% dự đoán ở mục II.1.8. Node trái giữ ~90% nên ít split và ít
   page mới hơn. Redistribute có I/O thấp hơn một chút (0,039) nhưng nằm trong ngưỡng 5%, và 90/10 có throughput cao
   hơn. Với các workload khác, 90/10 gần như không khác mặc định, nên rủi ro khi bật rất thấp.
2. **Redistribute before split: chọn khi chủ yếu đọc hoặc cập nhật.** Cây đầy 0,82 thay vì 0,69, ít hơn khoảng 16% số page,
   nên I/O giảm 12 đến 13% ở W3 và khoảng 9% ở W5. Đổi lại, insert ngẫu nhiên (W2) **tăng 59% I/O** (4,10 so với 2,57) vì
   phải đọc sibling và ghi thêm page; W7 tăng 6 đến 9%.
3. **Lazy delete: chọn khi delete nhiều (W7 uniform), giảm 5,3% I/O** vì bỏ được phần lớn các lần borrow và merge. Ở W7
   zipf nó cũng có I/O thấp nhất, nhưng bottom-up chỉ kém 2,8% và có throughput cao hơn nên được chọn.
4. **Split on overflow (bottom-up): I/O gần như mặc định.** Chênh dưới 1,5% ở mọi ô, trừ W1 (giảm 5,9%). Node đầy sớm muộn
   cũng bị split, chỉ khác thời điểm.
5. **Delete fix underflow:** không khác mặc định ở W1 đến W5, giảm dưới 0,5% ở W7.
6. **Linear node search: I/O giống hệt mặc định**, vì chỉ đổi chi phí CPU. Throughput ở W1 giảm 45%.

**Phép đo có đáng tin không?** Có hai kiểm tra chéo. Biến thể delete cho đúng cùng I/O với mặc định ở mọi workload không
có delete, và linear search cho cùng I/O ở mọi ô, đúng như phải thế. Chạy lại một cấu hình 10 lần (W5 uniform, mặc định)
cho mức nhiễu sau:

{{include data/rq2_noise.md}}

I/O chỉ dao động **0,5%**, còn throughput dao động 6% và p99 tới 12%. Vì vậy I/O là tiêu chí chính.

### 4. Các yếu tố có thể ảnh hưởng tính hợp lệ

- **Cache của hệ điều hành** không xóa được (cần quyền root) và CPU dùng chung với Windows. Điều này ảnh hưởng **thời gian**,
  không ảnh hưởng **số page I/O**, vì bộ đếm nằm ngay tại lệnh đọc và ghi file.
- **Buffer pool không đúng 5% ở N nhỏ** (mục II.3), nên không so số page đọc giữa N nhỏ và N lớn như thể cùng một tỉ lệ pool.
- **Mỗi lần chỉ đổi một tùy chọn**, nên chưa biết các tùy chọn kết hợp với nhau thế nào.
- **RQ2 chỉ đo ở một điểm** (N = 10⁶, page 4 KB, value 100 B); kết luận có thể khác ở cấu hình khác.
- **Một quy tắc kiểm tra ban đầu bị sai.** Quy tắc "hit + miss = fetch" quên rằng cấp page mới cũng tính là một fetch, nên
  84/178 dòng RQ2 mang cờ `sanity_ok = false`. Kiểm lại: ở cả 178 dòng, phần chênh **đúng bằng** số page mới được cấp. Số liệu
  đúng, chỉ quy tắc sai, và quy tắc đã được sửa trong chương trình.

## IV. Tính sáng tạo

1. **Một bộ benchmark dùng lại được, không chỉ một cài đặt B-tree.** Cấu trúc được đo nằm sau interface `index.Index`. Thêm B+tree,
   extendible hash hay LSM-tree không phải sửa bộ đo, quy trình hay phần phân tích.
2. **Đo bằng page I/O trên đĩa thật.** Con số này không phụ thuộc tốc độ máy, nên so trực tiếp được với định lý của bài giảng
   và mang sang môi trường khác vẫn đúng.
3. **Lý thuyết và số đo được ghép từng cặp.** Từ kích thước page, key và value, chương trình tính ra t, rồi mỗi dự đoán lý thuyết
   được đối chiếu với một cột số đo cụ thể.
4. **Kết quả là một bảng quyết định dùng được**, dựa trên các biến thể có thật trong DBMS: chọn đúng giảm tới 42% I/O, chọn sai có
   thể tăng 59%.
5. **Tự kiểm chứng.** Ví dụ trên slide được phát lại thành test, 36 tổ hợp tùy chọn được so với `map`, và mỗi lần đo đều kiểm tra lại
   toàn bộ cây.

**Hướng phát triển:** thêm B+tree (RQ3), extendible hash (RQ4), LSM-tree (RQ5) rồi so sánh cả bốn trên cùng ma trận workload (RQ6); đo
thêm W4, W6 và các tổ hợp tùy chọn; WAL để phục hồi sau sự cố.

## Phụ lục A. Kiểm chứng thuật toán trên ví dụ của bài giảng

Cây của slide 30, t = 3 (mỗi node 2 đến 5 key). Hai hình dưới vẽ trực tiếp từ output của chương trình và khớp từng bước với slide
30 đến 33 và 45 đến 49.

<img src="figures/fig_lecture_insert.png" alt="Các bước insert của bài giảng, vẽ từ output của chương trình">
<p class="caption">Hình 13. Insert B, Q, L, F. Viền cam: page vừa thay đổi; pN: số page trên đĩa.</p>

<img src="figures/fig_lecture_delete.png" alt="Các bước delete của bài giảng">
<p class="caption">Hình 14. Delete F, M, G, D, B: lần lượt các case 1, 2a, 2c, 3b, 3a. Sau case 3b root rỗng và chiều cao giảm từ 3 xuống 2.</p>

## Phụ lục B. Số liệu RQ2 đầy đủ (trung vị 3 lần lặp)

{{include data/rq2_all.md}}

## Tài liệu tham khảo

1. T. Cormen, C. Leiserson, R. Rivest, C. Stein. *Introduction to Algorithms*, 3rd ed., chương 18 (B-Trees).
2. Bài giảng môn học, *Lecture 6: B-Tree*.
3. A. C. Yao. "On random 2–3 trees." *Acta Informatica* 9, 1978 (fill factor ln 2 ≈ 69%).
4. G. Graefe. "Modern B-Tree Techniques." *Foundations and Trends in Databases* 3(4), 2011.
5. B. Cooper et al. "Benchmarking Cloud Serving Systems with YCSB." *SoCC* 2010.
6. J. Gray et al. "Quickly Generating Billion-Record Synthetic Databases." *SIGMOD* 1994 (bộ sinh Zipf).
7. SQLite, *Database File Format* (slotted page, freelist); PostgreSQL, `src/backend/access/nbtree/README`.
8. A. Aggarwal, J. S. Vitter. "The Input/Output Complexity of Sorting and Related Problems." *Communications of the ACM* 31(9), 1988.
9. R. Bayer, E. McCreight. "Organization and Maintenance of Large Ordered Indexes." *Acta Informatica* 1, 1972.

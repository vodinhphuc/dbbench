# Ngân hàng câu hỏi ôn thi: B-tree trên đĩa (dbbench)

Mỗi câu có câu trả lời ngắn và chỗ xem trong code. Tự che câu trả lời và trả lời to trước.

## A. Lý thuyết B-tree

**1. Định nghĩa B-tree bậc t? 5 tính chất?**
Key trong node tăng dần và kẹp giữa key của cha; node khác root có t−1 đến 2t−1 key; mọi leaf cùng độ
sâu; node n key có n+1 con; root ≥ 1 key. → `btree/check.go` kiểm đúng 5 điều này (inv 1 đến 5).

**2. Phát biểu và chứng minh định lý chiều cao.**
h ≤ log_t((n+1)/2). Ít nhất 2 node ở độ sâu 1, 2t^(i−1) node ở độ sâu i, mỗi node ≥ t−1 key:
n ≥ 1 + (t−1)·Σ_{i=1..h} 2t^(i−1) = 2t^h − 1. Code đếm L = h + 1 mức.

**3. Tại sao B-tree hợp với đĩa hơn cây binary cân bằng?**
Một node = một page; t lớn (16 với page 4 KB) làm cây rất thấp: 10⁶ key chỉ cần 4 đến 5 mức thay vì ~20
mức của cây AVL/đỏ-đen. Chi phí đĩa là số page đọc, chứ không phải số phép so sánh.

**4. Chi phí search?**
O(h) page đọc, O(t·h) so sánh nếu linear node search, O(log t · h) = O(log n) nếu binary search.
→ `Tree.Get` (`btree/tree.go`), `Tree.search` (`btree/node.go`).

**5. Vì sao chiều cao chỉ tăng khi split root?**
Split node thường chỉ thêm một node ở cùng mức và đẩy một key lên cha; chỉ khi root split thì mới có root
mới ở trên, mọi leaf cùng sâu thêm 1. → `insertPreemptive`, đoạn "a full root is split first".

**6. Vì sao chiều cao chỉ giảm khi root rỗng?**
Merge hai con của root cuối cùng làm root mất key cuối; con duy nhất trở thành root. → `shrinkOrUnpin`.

**7. Insert "one-pass" (preemptive) là gì? Lợi ích?**
Split mọi con đầy **trước khi** đi xuống, nên node đang đứng không bao giờ đầy, và key giữa luôn có chỗ
ở cha. Chỉ cần đi xuống một lần, không đi ngược lên. Cái giá: có khi split một node mà lần insert này
không làm tràn.

**8. SPLIT-CHILD làm gì, chính xác từng key?**
y đầy 2t−1 key: key t lên cha ở vị trí i; z nhận key t+1..2t−1 và con t+1..2t; y giữ key 1..t−1
và con 1..t. → `splitChild` (`btree/insert.go`).

**9. Các case delete? Ví dụ trên slide?**
1 (leaf: delete F); 2a (predecessor: delete M, L lên thay); 2b (successor); 2c (merge: delete G, D E + G + J K);
3a (borrow: delete B, C xuống, E lên); 3b (merge, root rỗng: delete D, chiều cao 3 → 2).
→ `TestDeleteLectureExample` chạy đúng 5 bước này.

**10. Vì sao one-pass delete đòi con phải có ≥ t key trước khi xuống?**
Để delete một key ở con đó vẫn còn ≥ t−1 key, không phải sửa ngược lên. Nếu con chỉ có t−1 thì borrow
(3a) hoặc merge (3b) trước.

**11. Merge 2 node t−1 key có vừa không?**
(t−1) + 1 (key của cha) + (t−1) = 2t−1 = vừa đúng một node đầy.

**12. Fill factor kỳ vọng? Tại sao?**
Key ngẫu nhiên: ln 2 ≈ 69% (Yao 1978). Key tăng dần, split 50/50: ~50%, vì nửa trái không bao giờ được
insert thêm. Đo được: 0,685 đến 0,702 (ngẫu nhiên) và 0,484 đến 0,497 (tăng dần).

**13. Số lần split trên mỗi insert?**
Trung bình < 1/(t−1). Đo được 0,047 với t = 16 (cận 0,067); key tăng dần chạm đúng cận 0,067.

## B. Thiết kế trên đĩa

**14. Vì sao page size chỉ 4096, 8192, 16384?**
Là bội của block 4096 B của hệ thống file và của sector vật lý; page lệch block khiến một lần ghi chạm
hai block (đọc-sửa-ghi). → `research/wonders/page-size.md`, `pager.Open`.

**15. Page 0 để làm gì?**
Meta page: magic, phiên bản, page size, key/value size, page root, chiều cao, số bản ghi, free list,
băm của options. `Alloc` không bao giờ trả 0.

**16. Free list hoạt động thế nào? Vì sao LIFO?**
Ngăn xếp nằm ngay trong các page trống (mỗi page trống lưu id page trống kế tiếp ở byte 16..23). Đẩy
và lấy chỉ cần biết đỉnh: O(1). Lấy ra tốn 1 lần đọc page (để biết page kế). Chỉ head và count lưu
trong meta. → `storage/pager/freelist.go`.

**17. Slotted page là gì, vì sao dùng?**
Header, rồi mảng slot (offset 2 B, xếp theo key) mọc từ trên xuống, ô dữ liệu mọc từ cuối page lên.
Insert vào giữa chỉ dịch slot (≤ 62 B), không dịch ô; binary search trên slot. → `storage/page/slotted.go`.

**18. Công thức K? Vì sao +10?**
K = ⌊(P−40)/(k+v+10)⌋: 8 B con trỏ con trái + 2 B slot cho mỗi key; con phải nhất nằm trong `aux1`.
4096/16/100 → K = 32, t = 16. → `storage/page/capacity.go`.

**19. Vì sao key big-endian còn header little-endian?**
Key so sánh bằng `bytes.Compare`; big-endian làm thứ tự byte = thứ tự số. Header không bao giờ so
sánh theo byte, nên dùng thứ tự tự nhiên của CPU.

**20. Checksum để làm gì?**
CRC32C trên cả page (trừ ô checksum): phát hiện ghi dở (torn write), lật bit, đọc nhầm page. Tính trước
khi ghi xuống, kiểm khi đọc lên (buffer pool).

**21. Buffer pool, Clock, pin, dirty?**
Frame cố định; `Fetch` pin, `Unpin` thả; page bị sửa đánh dấu dirty, được ghi xuống khi bị thay hoặc khi
`Flush`. Clock: kim quay qua các frame, bỏ qua frame đang pin, frame có bit tham chiếu thì cho "cơ hội
thứ hai" (delete bit, đi tiếp). → `storage/bufferpool/pool.go`.

**22. Fetch khác Read thế nào?**
Fetch = I/O logic (số node chạm vào, qua pool); Read = I/O vật lý (pool trượt, phải đọc đĩa). Misses
của pool = số Read của pager.

## C. Kết quả

**23. Chiều cao đo được có nằm trong cận không?**
Có, ở mọi N và page size (Hình rq1_height). Ví dụ N = 10⁷, 4 KB: L = 6, cận 5..6.

**24. Một lookup cache lạnh đọc mấy page? Vì sao ít hơn L?**
≤ L, thực tế 1,43 (L = 5) ở N = 10⁶, page 4 KB: các mức trên cùng (root và mức 2) nằm sẵn trong buffer pool sau vài
lookup đầu tiên, nên chỉ các mức dưới phải đọc đĩa.

**25. Tăng page size thì sao?**
t lớn hơn, cây thấp hơn, ít page đọc hơn mỗi lookup, nhưng mỗi page lớn hơn: tốn băng thông hơn và
một lần cập nhật nhỏ phải ghi lại cả page lớn.

**26. Tăng kích thước key/giá trị thì sao?**
K giảm (slide 6): key 8/16/64 B → K = 34/32/23 với value 100 B; value 16 B → K = 96. Cây cao hơn hoặc thấp hơn tương ứng.

**27. Variant nào tốt cho key tăng dần (W1)? Vì sao?**
90/10 split: giảm 42% số page ghi ở W1 (0,041 so với 0,071). Node trái giữ ~90%, nên khi insert tăng dần thuần thì fill factor ~87% thay vì ~48% (test), tức ít page hơn và ít ghi hơn. Với key ngẫu nhiên nó không khác default.

**28. Vì sao split bottom-up không ít hơn one-pass bao nhiêu khi key ngẫu nhiên?**
Cả hai cuối cùng đều split mọi node đầy lên; khác nhau ở thời điểm. Đo được chênh dưới 1% I/O. Nhưng bottom-up chỉ fetch ~5 page/insert so với ~10: Put default đi xuống hai lần (tìm key trước để ghi đè không split nhầm, rồi mới insert); lần hai trúng pool nên I/O đĩa như nhau.

**29. Lazy delete được gì, mất gì?**
Được: ít borrow/merge hơn, ít ghi hơn khi delete. Mất: node có thể chỉ còn 1 key, fill factor giảm, cây có thể cao
hơn mức cận của định lý (định lý giả sử ≥ t−1 key mỗi node).

**30. Redistribute before split (redistribute) được gì, mất gì?**
Fill factor cao hơn (~82% thay vì 69% với key ngẫu nhiên), ít node hơn; nhưng phải đọc thêm page sibling và
ghi 3 page (cha + 2 con), nên tốn I/O hơn mỗi lần insert. Đo được: đọc ít hơn 11 đến 13% (W3, W5), nhưng W2 (insert ngẫu nhiên) tăng 59% I/O (4,10 so với 2,57).

**31. Vì sao tiêu chí chọn dùng I/O chứ không dùng thời gian?**
Thời gian phụ thuộc máy (WSL, cache hai tầng, CPU dùng chung); số page I/O chỉ phụ thuộc thuật toán và
cấu hình, nên mang sang máy khác vẫn đúng, và so được với lý thuyết.

## D. Câu hỏi "nếu ... thì sao"

**32. Chương trình crash giữa chừng thì sao?**
Không có WAL: những gì sau `Flush` cuối có thể mất. Page bị free sau lần `Flush` cuối có thể bị "rò"
(không nằm trong free list) nhưng dữ liệu cũ không hỏng. Phục hồi sau crash nằm ngoài phạm vi.

**33. Free một page hai lần?**
Tạo vòng trong free list, `Alloc` trả cùng page hai lần. Cây không bao giờ làm vậy; `Check()` phát
hiện page bị tham chiếu hai lần hoặc tổng số page không khớp.

**34. Mở file với cấu hình khác?**
`ErrBadMeta` (so page size, key/value size, engine, băm options). Trước khi sửa có lỗi mất dữ liệu: file
2 page 4 KB bị coi là "file mới 8 KB".

**35. Key đã có thì Put làm gì?**
Ghi đè giá trị tại chỗ, không đổi hình cây. One-pass insert phải tìm trước, vì nếu không nó sẽ split
node không cần thiết trên đường đi.

**36. B-tree khác B+tree thế nào (RQ3)?**
B+tree chỉ lưu giá trị ở leaf, internal node chỉ có key + con: K internal node = 156 với page 4 KB (so với 32),
cây thấp hơn nữa; các leaf nối với nhau nên quét theo khoảng nhanh. B-tree có thể dừng sớm ở internal node.

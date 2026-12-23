| workload | phân phối | được chọn (§6.4) | I/O/op | I/O thấp nhất | I/O/op mặc định | giảm so với mặc định | ops/s |
|---|---|---|---|---|---|---|---|
| W1 | uniform | tách 90/10 | 0.041 | chia lại trước khi tách (0.039) | 0.071 | 42.0% | 1,922,910 |
| W2 | uniform | tách khi tràn (bottom-up) | 2.559 | tách khi tràn (bottom-up) (2.559) | 2.570 | 0.4% | 270,587 |
| W3 | uniform | chia lại trước khi tách | 1.230 | chia lại trước khi tách (1.230) | 1.392 | 11.6% | 559,701 |
| W3 | zipf | chia lại trước khi tách | 0.708 | chia lại trước khi tách (0.708) | 0.817 | 13.3% | 760,902 |
| W5 | uniform | chia lại trước khi tách | 1.723 | chia lại trước khi tách (1.723) | 1.886 | 8.6% | 426,450 |
| W5 | zipf | chia lại trước khi tách | 1.057 | chia lại trước khi tách (1.057) | 1.165 | 9.3% | 602,097 |
| W7 | uniform | xóa lười | 2.493 | xóa lười (2.493) | 2.632 | 5.3% | 271,810 |
| W7 | zipf | tách khi tràn (bottom-up) | 2.157 | xóa lười (2.098) | 2.165 | 0.3% | 318,378 |

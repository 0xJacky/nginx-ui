package basic_auth

// vectors is the output of "openssl passwd -apr1" and "openssl passwd -6".
var vectors = []struct{ password, salt, want string }{
	{"Hello world!", "saltstring", "$6$saltstring$svn8UoSVapNtMuq1ukKS4tPQd8iKwSMHWjl/O817G3uBnIFNjnQJuesI68u4OTLiBFdcbYEdFCoEOfaS35inz1"},
	{"a", "abcdefgh", "$apr1$abcdefgh$G8IsPsylW5ROvIKsQMRG61"},
	{"a", "abcdefghijklmnop", "$6$abcdefghijklmnop$5IETrK7DfmBLCcDDd2uUkHSMDWAJF6Icsj01AxgOg03tQ1u38QhUaKCWDwYi/e/EJYW.XtfPCzI7EG7M7zlvZ."},
	{"password", "abcdefgh", "$apr1$abcdefgh$FBwExRW4dCc8aL.OvjpIE1"},
	{"password", "abcdefghijklmnop", "$6$abcdefghijklmnop$0aenUFHf897F9u0tURIHOeACWajSuVGa7jgJGyq.DKZm/WXl/IZFvPbneFydBjomEOgM.Sh1m0L3KsS1.H5b//"},
	{"pä:ss wörd", "abcdefgh", "$apr1$abcdefgh$er39VkQ/zzyJPZdhq0Hr0."},
	{"pä:ss wörd", "abcdefghijklmnop", "$6$abcdefghijklmnop$mFk.aU6WKH5WH7gpfuzMJTXFsBHeKl704PZhKJUYJr.jcjTlUgSzENe8KgGmsmwHHxQOGoohVWexXyxWkIUZJ0"},
	{"<long>", "abcdefgh", "$apr1$abcdefgh$P9YHEH9n7i0FEVvXSFzOB1"},
	{"<long>", "abcdefghijklmnop", "$6$abcdefghijklmnop$isggAq2oZw0rBVQ17KJDX7p283gX.VweS757y8GxIBRcTQiB0wqa.QXOsXfUZEeZGymj2kNwkRLg8mwL9neqT/"},
}

# just clone in your project and clean up then use
rm -rf .gi* README.md LICENSE
sed -i '1s/.*/module msg/' go.mod
cat > ../go.work << EOF
go 1.27.4

use (
    ./msg
)
EOF
rm uselib.sh
// A plain desktop program for the end-to-end tests. Compiled on the runner (csc) and copied under the names
// the tests need (vlc.exe for an off-task program, studyapp.exe for one a study rule names), so a real
// window of a real process with that file name is in front. Usage: <name>.exe "Window title"
using System;
using System.Drawing;
using System.Windows.Forms;

static class FakeApp {
  [STAThread]
  static void Main(string[] args) {
    var f = new Form();
    f.Text = args.Length > 0 ? args[0] : "Test program";
    f.Width = 900;
    f.Height = 560;
    f.StartPosition = FormStartPosition.Manual;
    f.Location = new Point(120, 120);
    f.BackColor = Color.FromArgb(40, 44, 52);
    var l = new Label();
    l.Text = f.Text;
    l.ForeColor = Color.White;
    l.Font = new Font("Segoe UI", 20);
    l.AutoSize = true;
    l.Location = new Point(30, 30);
    f.Controls.Add(l);
    Application.Run(f);
  }
}
